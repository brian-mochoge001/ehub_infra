# Identity Service

National-ID verification for age-gated eHub mini-services. The first consumer is
eLiquor, which calls `CheckLiquorEligibility` before creating any order. The
service owns the isolated `identity` schema and exposes gRPC plus a health
endpoint; the gateway is the app-facing HTTP/JSON entry point.

Auth remains the owner of account names. Identity snapshots the account name at
submission for reviewer matching, but it never writes `public.users`. The
service records explicit consent, keeps only a peppered HMAC-SHA256 hash and the
last four digits of the document number, and deletes raw ID/selfie evidence
after a review decision.

## Database

Apply the migration as the table owner before starting the service:

```powershell
psql $env:DATABASE_URL -f migrations/001_identity.sql
```

Then apply `infra/db/contracts.sql` so the `ehub_identity` role can reach the
schema. The runtime role must use `search_path=identity` (the contract sets it).
The migration is mounted in Compose as `15f_identity.sql`, before
`16_contracts.sql`.

`identity.verifications.user_id` references `public.users(id) ON DELETE CASCADE`,
so deleting the account removes verification metadata. The service also exposes
`DeleteMyIdentity` for an explicit purge. A six-hour sweeper expires unlinked
uploads after one hour and removes evidence files left behind by a database
cascade.

## Configuration

- `DATABASE_URL` - required, e.g.
  `postgres://ehub_identity:ehub-dev-identity@localhost:5432/ehub_db?sslmode=disable`.
- `JWT_SECRET` - shared HS256 session key; change the development default outside
  development.
- `PORT` - HTTP health port, default `9011`.
- `GRPC_PORT` - gRPC port, default `9111`.
- `GO_ENV` - `development` by default; non-development rejects the development
  JWT secret and pepper.
- `AUTH_GRPC_ADDR` - auth-service gRPC address, default `localhost:9101`.
- `IDENTITY_EVIDENCE_DIR` - private evidence directory, default
  `data/identity-evidence`. Production must replace the local store with
  encrypted object storage.
- `IDENTITY_EVIDENCE_MAX_BYTES` - per-image limit, default 5 MiB; maximum 5 MiB.
- `IDENTITY_ID_PEPPER` - server-side pepper for the document-number hash. Change
  it outside development; rotating it invalidates duplicate-ID detection.
- `KYC_PROVIDER` - only `manual` is implemented. Any other value fails startup
  until a provider adapter (Smile ID/Dojah/webhook) exists.

## gRPC API

All RPCs require a session token. Admin RPCs additionally require `admin` or
`executive_admin`; the gateway enforces the same role gate.

User:

- `UploadEvidence` - one `image/jpeg`, `image/png` or `image/webp` image; `kind`
  is `front`, `back` or `selfie`. It returns an unlinked evidence id.
- `SubmitVerification` - requires front, selfie and (for a national ID) back
  evidence plus `consent_version`. It opens a `pending` manual review.
- `GetMyVerification` / `CancelMyVerification`.
- `DeleteMyIdentity` - removes verification rows and evidence files.
- `CheckLiquorEligibility` - internal gate for liquor-service. It returns true
  only for an approved, in-date, 18+ verification whose name matched the account,
  plus the verified full name so the order recipient can be locked to it.

Admin:

- `ListVerificationQueue` - defaults to `pending`/`processing`, oldest first.
- `GetVerification` and `DownloadEvidence`.
- `ReviewVerification` - approve or reject. Approval requires the reviewer to
  enter the name, document number, date of birth and optional expiry read from
  the ID. Name mismatch, under-18, expired ID and duplicate-ID reuse are
  rejected. There is no auto-approval path.

Gateway routes:

- `POST /api/v1/gateway/identity/evidence?kind=front|back|selfie` (raw image
  body), `POST /identity/verifications`, `GET /identity/me`,
  `GET /identity/eligibility`, `POST /identity/verifications/cancel`,
  `DELETE /identity/me`.
- `GET /api/v1/gateway/admin/identity/queue`,
  `GET /admin/identity/verifications/:id`,
  `GET /admin/identity/verifications/:id/evidence/:kind`,
  `POST /admin/identity/verifications/:id/review`.

The consumer app uses these routes from `app/identity/verify.tsx` and
`app/listings/eliquor.tsx`. The admin app's `/identity` queue and detail pages
stream evidence through a server-side proxy so the browser never receives the
gateway token or service URL. Both are typechecked; live gateway/device testing
is still required.

## Verification lifecycle

- `pending` / `processing` - evidence is attached and awaiting review.
- `approved` - name matched, holder is 18+, ID is in date, and the document
  hash is not approved on another account. Evidence is deleted.
- `rejected` / `cancelled` - evidence is deleted; the user can retry.
- `superseded` - replaced by a newer approval for the same user.
- `expired` - the ID or verification expiry has passed; eligibility fails.

One open review per user and one approved identity per user are enforced by
partial unique indexes. A re-verification keeps the prior approval live until
the new review actually passes, so a rejected retry does not remove eligibility.
The unique document-hash index prevents the same national ID from verifying two
accounts.

## Development checks

```powershell
gofmt -w .
go test ./...
go vet ./...
go build ./...
```
