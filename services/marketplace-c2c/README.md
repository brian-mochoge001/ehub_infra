# Marketplace C2C

The C2C marketplace owns peer-to-peer listings. Sellers are created from the authenticated user's `user_id`; clients cannot choose a seller ID. A seller may have at most five listings, matching the legacy contract.

## Configuration

Set `DATABASE_URL` to the shared PostgreSQL database and `JWT_SECRET` to the same signing secret used by the auth service. Do not use the development JWT secret in production. The service listens on HTTP port `9006` (gRPC `9106`) by default; override them with `PORT` and `GRPC_PORT`.

The mobile app exchanges its Firebase token at `/api/v1/auth/sync` with `include_session_token: true`. Both auth service and marketplace C2C must use the same `JWT_SECRET`; the app stores the returned session token in platform SecureStore and sends it as a bearer token when creating a listing.

## Database migration

The legacy schema enables and forces row-level security on `c2c_listings` but does not define policies for that table. Apply the added policy migration once to the shared database:

```powershell
psql $env:DATABASE_URL -f services/marketplace-c2c/migrations/001_c2c_listing_policies.sql
```

It permits public reads of available listings and restricts writes and non-public reads to the listing owner's authenticated user ID.

## Routes

All routes are under `/api/v1`:

- `GET /c2c/listings` (also `GET /listings`) returns available listings as an array.
- `GET /c2c/listings/seller/:sellerId` returns a seller's available listings.
- `GET /c2c/listings/:id` returns one available listing.
- `POST /c2c/listings` requires `Authorization: Bearer <auth-service-JWT>` and accepts `title`, `price`, and optional listing fields. A maximum of three image URLs is accepted.

## Run

From the repository root, install workspace dependencies and run `npm --workspace services/marketplace-c2c run build` or `npm --workspace services/marketplace-c2c start`.
