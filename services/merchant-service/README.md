# Merchant Service (`merchant-service`)

The vendor registry for the eHub ecosystem. It owns merchant profiles,
verification state, multi-service capability enrollment (`efood`, `estay`,
`egrocery`, `elaundry`, `ehealth`, and so on), URL-backed KYC documents with
per-document review metadata, owner-issued staff invitations and store RBAC, and
the append-only verification log. Estay reads this service over gRPC to enforce
the host onboarding and publish gate; `apps/admin` uses it through the gateway
for document and status review; `apps/merchant` uses it for verification and
staff management.

## API endpoints

The route list below is the gateway surface. Invitation acceptance is
`/api/v1/gateway/staff/invitations/accept`; the admin queue is
`/api/v1/gateway/admin/verification`. Internally, the service listens under
`/api/v1/merchants`, `/api/v1/staff` and `/api/v1/verification` (admin only).

Authenticated:

- `POST /merchants` - register a store owned by the caller.
- `GET /merchants/me` - list stores owned by the caller plus stores where the
  caller has an active staff membership.
- `GET /merchants/:id/manage` - read the private record, including contact PII,
  when the caller owns it or has an active staff membership. The response also
  returns `access_role`, `is_owner` and the role's permissions.
- `POST /merchants/:id/capabilities` - enroll in a mini-service vertical.
  The capability starts `pending`. Only the owner may enroll.
- `GET /merchants/:id/capabilities` - list the store's capabilities, including
  review metadata, for the owner or active staff.
- `POST /merchants/:id/documents` - add URL-backed evidence. Types are
  `id_proof`, `business_license`, `tax_certificate`, `permit` and `other`; only
  absolute HTTP(S) URLs are accepted.
- `GET /merchants/:id/documents` - list evidence and per-document decisions.
  Owners are scoped to their own store; admins may read any store.
- `POST /merchants/:id/verification/submit` - move `pending`,
  `documents_requested` or `rejected` to `under_review`. At least one document
  is required and the transition is audited.
- `POST /merchants/:id/staff` - invite an existing user by id with role
  `manager`, `cashier` or `delivery`. Returns the one-time invitation token.
- `GET /merchants/:id/staff` - owner-only roster with status, role and any
  outstanding invitation token.
- `PUT /merchants/:id/staff/:staffId` - owner-only change of role and/or
  `active`/`suspended` state. Suspending clears the invitation token.
- `POST /staff/invitations/accept` - the signed-in invitee consumes the token.
  The token only activates for the invited user id.

Internal gRPC (not exposed by the gateway):

- `CheckMerchantAccess` - the caller's user id comes from the authenticated gRPC
  context. It returns `NotFound` when the caller is not an active member;
  otherwise it reports the role, owner flag, permissions and whether the role
  holds a requested permission such as `approve_pickup`. Dispatch can use it
  after a `businesses` ↔ `merchants` mapping is backfilled; it is not a
  replacement for that mapping.

Admin only (`admin` or `executive_admin`):

- `GET /admin/verification/queue` - filterable queue (`status`, `q`, `limit`,
  `offset`) with document counts and the latest evidence timestamp.
- `GET /admin/verification/:id` - merchant contact PII, documents, capabilities
  and verification history.
- `POST /admin/verification/:id/documents/:documentId/review` - set a document
  to `pending`, `verified` or `rejected`, with reviewer metadata and notes.
- `PUT /merchants/:id/status` - change merchant verification status. Every
  transition is written to `merchant_verification_logs`.
- `PUT /merchants/:id/capabilities/:service/status` - approve, suspend or return
  a capability to `pending`. The reviewer id, timestamp and optional note are
  stored on the capability.

Public storefront read:

- `GET /merchants/:id` returns a safe profile through the gateway. The gateway
  strips `owner_id`, `phone_number` and `email` from the public response. Owners
  must use `/merchants/:id/manage`.

## Database

Apply the migrations with the table owner, then the ownership contracts:

```powershell
psql $env:DATABASE_URL -f migrations/001_merchant.sql
psql $env:DATABASE_URL -f migrations/002_capability_review.sql
psql $env:DATABASE_URL -f migrations/003_document_review.sql
psql $env:DATABASE_URL -f migrations/004_staff_rbac.sql
psql $env:DATABASE_URL -f infra/db/contracts.sql
```

The runtime role is `ehub_merchant`, which has table-level grants on the merchant
tables and no access to other domains.

## Configuration

- `DATABASE_URL` - required, e.g.
  `postgres://ehub_merchant:ehub-dev-merchant@localhost:5432/ehub_db?sslmode=disable`.
- `JWT_SECRET` - the shared HS256 session key.
- `PORT` - HTTP port, default `9008`.
- `GRPC_PORT` - gRPC port, default `9108`.
- `GO_ENV` - `development` by default.

## Approval model

Merchant verification, document review and capability approval are separate:

- `merchants.verification_status` records the business/KYC review.
- `merchant_documents.status` records per-document review (`pending`,
  `verified`, `rejected`) with reviewer id, timestamp and notes.
- `merchant_capabilities.status` records whether a specific mini-service may
  operate (`pending`, `active`, `suspended`).

An owner cannot submit for review without evidence. A document decision does not
change the store status; the reviewer approves/requests documents/rejects the
store explicitly, and every store transition appends a verification log row.
Estay requires both an approved, active merchant and an active `estay`
capability before a host can publish a listing. Enrolling in eStay does not
approve it, and a self-assigned `host` or `vendor` role from `/auth/sync` is not
verification.

Store staff are separate from global session roles. An invitation is a one-time
token bound to the invited user id, and membership grants access only while its
status is `active`. The owner is implicit and cannot be invited as staff.
`manager` gets `view_orders`, `manage_orders` and `approve_pickup`; `cashier`
gets `view_orders` and `approve_pickup`; `delivery` is read-only for orders.
Only the owner can manage staff, verification, capabilities or the store
profile. Dispatch's current merchant queue still authorizes through the
monolith's `business_staff`; merchant-service staff do not grant dispatch access
until a `businesses` ↔ `merchants` mapping exists.

Document evidence is URL-backed today. Object storage, signed uploads, MIME/size
validation, malware scanning and retention are future work.

## Development checks

```powershell
gofmt -w .
go test ./...
go vet ./...
go build ./...
```
