# eHub Merchant

SvelteKit workspace for business owners and staff. The first shipped vertical is
**eHub Estay**: a host links an owned merchant store, creates several properties,
manages their photos, amenities, pricing and calendar, and accepts or declines
booking requests. A stay can only be published when the store is approved and
its eStay capability is active.

The store page also owns merchant verification: the owner adds URL-backed
identity/business evidence, sees per-document review notes and submits the store
for review. Document decisions and the store-level approval are handled by an
administrator in `apps/admin` or through the gateway. Owners can also invite
existing eHub users as `manager`, `cashier` or `delivery` staff; active staff
see the store but cannot manage verification, capabilities or the roster.

## How it talks to the backend

The browser never calls a service directly. SvelteKit is a small BFF:

- the browser holds an `httpOnly` `ehub_session` cookie;
- `hooks.server.ts` validates that cookie against the gateway;
- every load/action calls `GATEWAY_URL`, and the gateway forwards the bearer
  token to the owning gRPC service.

Listing pages never call Postgres, and no service is reached except through the
gateway. This mirrors the eventual production shape where the web app is
deployed separately from the gateway.

## Local development

1. Start Postgres (and, if you want, the full local stack) from the repo root:

   ```sh
   docker compose -f infra/docker-compose.yml up -d postgres
   ```

2. Start `auth-service`, `merchant-service`, `estay-service` and the `gateway`.
   The gateway defaults to `http://localhost:9107` for Estay,
   `http://localhost:9108` for merchant and `http://localhost:9101` for auth; set
   `ESTAY_GRPC_ADDR`/`MERCHANT_GRPC_ADDR`/`AUTH_GRPC_ADDR` if yours differ.
   `estay-service` must also receive `MERCHANT_GRPC_ADDR` so it can enforce the
   approval gate. Session validation goes through the gateway to `auth-service`,
   so auth must be running even for the development-token login.

   `auth-service` needs Firebase Admin credentials at startup. For token-only
   local work without them, set `FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099` and
   `GCLOUD_PROJECT=ehub-dev`; session JWTs are validated locally with
   `JWT_SECRET`, so the emulator is never called.

3. Copy `.env.example` to `.env` and set `GATEWAY_URL` plus either
   `FIREBASE_API_KEY` or `ALLOW_DEV_SESSION=true`.

4. Run the app:

   ```sh
   bun install
   bun run dev
   ```

### Sign-in options

- **Firebase**: set `FIREBASE_API_KEY`. The login form signs in with Firebase,
  then exchanges the ID token at `POST /auth/sync` with `role=host`. The
  returned eHub session is stored in the httpOnly cookie.
- **Development token**: with `ALLOW_DEV_SESSION=true` (or under
  `vite dev`), the login page also accepts an existing session token. Mint one
  with `auth.NewValidator(secret).Generate(userID, []string{"host"})`.

Production must not enable `ALLOW_DEV_SESSION`, and the gateway/auth service
must be configured with a real JWT secret and Firebase credentials.

## Vendor onboarding and verification

1. On **Merchants**, register a store. It starts `pending`.
2. On the store detail page, enroll **eStay**. The capability starts `pending`.
3. Add at least one verification document. Supported types are `id_proof`,
   `business_license`, `tax_certificate`, `permit` and `other`; the URL must be
   absolute HTTP(S).
4. Submit the store for review. It moves to `under_review`; submission is
   refused with `412` until at least one document exists.
5. An administrator reviews the documents and then decides the store status and
   capability separately. The admin account needs `admin` or `executive_admin`.
   `/auth/sync` cannot self-assign those roles; grant them operationally and
   sign in again. For a local database:

   ```sql
   INSERT INTO user_roles (user_id, role)
   VALUES ('<ADMIN_USER_ID>', 'admin')
   ON CONFLICT DO NOTHING;
   ```

   The reviewer can use `apps/admin`, or the gateway directly:

   ```sh
   curl -X POST "$GW/admin/verification/$MERCHANT_ID/documents/$DOCUMENT_ID/review" \
     -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
     -d '{"status":"verified","notes":"Matches the registered business name"}'

   curl -X PUT "$GW/merchants/$MERCHANT_ID/status" \
     -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
     -d '{"status":"approved","reason":"Documents verified"}'

   curl -X PUT "$GW/merchants/$MERCHANT_ID/capabilities/estay/status" \
     -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
     -d '{"status":"active","reason":"Listing standards met"}'
   ```

6. On **Profile**, link the host workspace to the approved store and check the
   "Ready to publish" badge.
7. Publish a complete listing. If the store is pending/suspended or eStay is not
   active, the gateway returns 403 and the listing stays a draft.

The browser never sees `owner_id`, `phone_number` or `email` on the public
storefront route; the merchant app reads the private record through
`GET /merchants/:id/manage`.

## Store staff

1. On the store detail page, the owner enters an existing eHub user id and picks
   a role. The response shows a one-time invitation link.
2. The invited user signs in and opens **Accept invitation** (or
   `/invitations/accept?token=...`), then accepts it. The link only works for
   that user id and only once.
3. The store appears under **Stores & Capabilities** for the active member. The
   store page shows a role badge; verification and staff controls are hidden.
4. The owner can change a member's role or set the member to `suspended`.
   Suspension removes access but keeps the membership row for audit.
5. Role permissions are published for order surfaces: manager has order
   management and pickup approval, cashier has pickup approval, and delivery is
   read-only. The order queue is live, but dispatch still authorizes it through
   the monolith's `business_staff` until a storefront mapping is added.

## Order queue

`/orders` is the merchant and cashier order queue. It reads
`GET /dispatch/merchant/deliveries` through the gateway and polls every ten
seconds while the tab is visible; there is no merchant SSE stream yet.

1. **Pickup queue** (the default) lists `picked_up` deliveries. Open the
   courier's pickup photo, then **Release order** to mark it out for delivery.
   **Reject pickup photo** keeps the delivery in `picked_up` so the courier can
   retake it; the reason is shown on the card.
2. A delivery without a pickup photo, or with a rejected one, cannot be
   released until the courier uploads a new photo.
3. **In progress** adds `requested`, `assigned` and `out_for_delivery`. A
   requested or assigned order offers **Mark packed**, which stamps
   `vendor_ready_at`; the courier cannot pick it up before that.
4. **Delivered**, **Cancelled** and **All** cover the remaining states. The
   page shows the order total, the courier fee, the assigned courier and the
   release/confirmation times. Times are UTC.

Dispatch still authorizes this queue against the monolith's `businesses` and
`business_staff` tables, not merchant-service's `merchant_staff`. The caller
must own the business or be an active `manager`/`cashier` in it. Store
invitations accepted in this app do not grant queue access until the
`businesses` ↔ `merchants` mapping exists. The delivery payload also has no
customer contact details or item list, so the queue shows the sub-order id and
totals rather than a customer address.

## Checks

```sh
bun run check
bun run build
```

The host UI is intentionally a first slice: managed document uploads, reviews,
payments, guest messaging, notifications and the multi-business switcher are
tracked in the root `CHANGELOG.md` as planned work. Evidence is currently
URL-backed; the app does not upload files.
