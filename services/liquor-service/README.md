# Liquor Service

eLiquor catalogue and gated checkout drafts for the eHub ecosystem. The service
owns the isolated `liquor` schema and exposes gRPC plus a health endpoint; the
gateway is the app-facing HTTP/JSON entry point.

An order can only be created for a caller with an approved, 18+, in-date national-ID
verification from identity-service, and the delivery name must match the name on
that approved ID. It starts as an unpaid `pending_payment` stock hold that expires
after a short window. `PayOrder` debits the caller's wallet and records the paid
state before requesting a delivery from dispatch-service.

Dispatch is a separate lifecycle: a failed handoff never reverses or cancels
payment, and `RequestOrderDelivery` retries it. Courier cancellation is handled
by dispatch before pickup and does not change the liquor order's paid state.

## Database

Apply the migration as the table owner before starting the service:

```powershell
psql $env:DATABASE_URL -f migrations/001_liquor.sql
```

Then apply `infra/db/contracts.sql` so the `ehub_liquor` role can reach the
schema. The runtime role must use `search_path=liquor` (the contract sets it).
The migration is mounted in Compose as `15g_liquor.sql`, before
`16_contracts.sql`, and seeds the category list. Apply
`003_liquor_dispatch.sql` after `002_liquor_payments.sql`.

All money is KES. Prices and totals are computed from the server-side product
row in a transaction; the client never supplies a price. A store belongs to an
optional `merchant_id`, but merchant self-service and a merchant-to-liquor-store
ownership link are not implemented yet.

## Configuration

- `DATABASE_URL` - required, e.g.
  `postgres://ehub_liquor:ehub-dev-liquor@localhost:5432/ehub_db?sslmode=disable`.
- `JWT_SECRET` - shared HS256 session key; change the development default outside
  development.
- `PORT` - HTTP health port, default `9012`.
- `GRPC_PORT` - gRPC port, default `9112`.
- `GO_ENV` - `development` by default; non-development rejects the development
  JWT secret.
- `IDENTITY_GRPC_ADDR` - identity-service gRPC address, default
  `localhost:9111`.
- `WALLET_GRPC_ADDR` - wallet-service gRPC address, default `localhost:9102`.
- `DISPATCH_GRPC_ADDR` - dispatch-service gRPC address, default `localhost:9103`.
- `LIQUOR_ORDER_HOLD_MINUTES` - unpaid stock-hold window, default `15`; valid
  range 1-120.

The service fails closed on checkout when identity-service is unavailable. It
does not read `public.users`, `identity.*` tables or any merchant table.

## gRPC API

Public (no session token):

- `ListCategories`
- `ListStores` - optional city/query, paged.
- `ListProducts` / `GetProduct` - active products in active stores only.

Authenticated:

- `CreateOrder` - KYC gate, verified-recipient-name check, server-side pricing,
  one store per order, stock reservation with row locks. It returns a
  `pending_payment` / `unpaid` order.
- `ListMyOrders` / `GetOrder` - scoped to the caller.
- `PayOrder` - wallet debit with an order-scoped idempotency key; payment is
  committed before dispatch is attempted.
- `RequestOrderDelivery` - retries the handoff for a paid order.
- `CancelOrder` - only a `pending_payment` order can be cancelled; stock is
  released in the same transaction.

Admin (`admin` or `executive_admin` at the gateway and in gRPC):

- `CreateStore`
- `CreateProduct`
- `UpdateProductStock` - set stock and optionally `draft`/`active`/`archived`.

Gateway routes:

- Public: `GET /api/v1/gateway/liquor/categories`, `/liquor/stores`,
  `/liquor/products`, `/liquor/products/:id`.
- Authenticated: `POST /liquor/orders`, `GET /liquor/orders`,
  `GET /liquor/orders/:id`, `POST /liquor/orders/:id/pay`,
  `POST /liquor/orders/:id/dispatch`, `POST /liquor/orders/:id/cancel`.
- Admin: `POST /admin/liquor/stores`, `POST /admin/liquor/products`,
  `PUT /admin/liquor/products/:id/stock`.

## Order lifecycle

- `pending_payment` - unpaid stock hold with `expires_at`; cancellation/expiry
  releases reserved stock.
- `paid` - the wallet debit succeeded; this state is never changed by dispatch.
- `dispatch_status` - `pending`, `requested` or `failed`, independent of the
  payment status. Failed requests can be retried without another debit.
- `cancelled` - the caller released the hold before expiry.
- `expired` - the reaper released an unpaid hold whose window passed.

Creation checks KYC and the recipient name first, then validates the store and
every product, locks the product rows, copies name/brand/unit price into the
order snapshot and decrements stock. Cancellation and expiry add the quantities
back exactly once. An order belongs to one store; a multi-vendor basket is not
supported yet.

## Known limits

- No card/M-Pesa charge, payment callback, refund, or courier-fare collection.
  The paid order amount currently covers products only; dispatch computes a
  delivery fare for the courier task, but no collection/settlement is wired.
- Dispatch task and courier proof lifecycle are available through dispatch;
  recipient-ID capture at handover is not yet implemented.
- Catalogue creation is admin-only; merchant self-service is deferred.
- The consumer `apps/ehub/app/listings/eliquor.tsx` now uses the gateway
  catalogue, eligibility and order routes, but the KYC image picker/native
  upload path needs a development build and has not been run against a live
  gateway in this workspace. Payment status stays paid if courier dispatch
  fails; the order screen exposes a retry.

## Development checks

```powershell
gofmt -w .
go test ./...
go vet ./...
go build ./...
```
