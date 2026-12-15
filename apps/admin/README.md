# eHub Admin

SvelteKit BFF for internal operations. The shipped console covers merchant
verification: a filterable review queue, merchant detail with contact PII,
document decisions, store status changes, mini-service capability approval and
the verification audit log.

## Security model

- The browser never calls `merchant-service`, Postgres, or any other backend
  directly. Every load/action calls `GATEWAY_URL`.
- Sign-in uses Firebase email/password and exchanges the ID token at
  `POST /auth/sync`. The app asks for the ordinary `user` role; it does not
  request `admin` or `executive_admin`.
- After `/auth/sync`, the app checks the database-assigned roles. It stores an
  httpOnly `ehub_admin_session` cookie only when the roles include `admin` or
  `executive_admin`; otherwise it returns `403` and keeps no session.
- The admin cookie is separate from the merchant app's `ehub_session` cookie, so
  both apps can run on localhost without overwriting each other.
- The gateway and `merchant-service` both enforce the admin role. The service
  re-checks authorization after the gateway check.

## Local development

1. Start the backend stack, including `auth-service`, `merchant-service`,
   `estay-service` and the gateway:

   ```sh
   docker compose -f infra/docker-compose.yml up -d postgres redis auth-service merchant-service estay-service gateway
   ```

2. Copy `.env.example` to `.env` and set `GATEWAY_URL` plus either
   `FIREBASE_API_KEY` or `ALLOW_DEV_SESSION=true`.

3. Install and run:

   ```sh
   bun install
   bun run dev
   ```

   Vite defaults to `5173`. If the merchant app already uses that port, start
   the admin console on another one:

   ```sh
   bun run dev -- --port 5174
   ```

### Sign-in options

- **Firebase:** set `FIREBASE_API_KEY`; the login form signs in with Firebase
  and then calls `/auth/sync`.
- **Development token:** with `ALLOW_DEV_SESSION=true` (or under `vite dev`),
  paste an existing session token. Mint one with
  `auth.NewValidator(secret).Generate(userID, []string{"admin"})`.

A fresh local database has no administrator. Grant the role operationally, then
sign in again so the token includes it:

```sql
INSERT INTO user_roles (user_id, role)
VALUES ('<ADMIN_USER_ID>', 'admin')
ON CONFLICT DO NOTHING;
```

Production must not enable `ALLOW_DEV_SESSION`; use Cloudflare Zero Trust or
equivalent network protection in addition to the application role check.

## Workflow

1. The owner adds URL-backed evidence in `apps/merchant` and submits the store.
2. The admin filters **Verification** by `under_review` or searches by name.
3. Opening the merchant shows owner contact details, documents, capability
   state and verification history.
4. Each document is verified, rejected, or returned to pending with a note.
   This does not change the merchant's status.
5. The reviewer separately approves/requests documents/rejects the store. Store
   status changes append an audit row.
6. Capabilities (`estay`, `efood`, etc.) are approved independently; Estay
   requires an approved store and an active eStay capability to publish.

Evidence is URL-backed today. Signed uploads, MIME/size validation and retention
are not implemented.

## Checks

```sh
bun run check
bun run build
```

The app has no direct database URL and no service gRPC address.
