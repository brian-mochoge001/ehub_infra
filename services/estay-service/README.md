# Estay Service

Go accommodation service for the eHub ecosystem: hosts list properties, guests
search by destination and dates, and bookings reserve a listing without
double-booking it. It owns the isolated `estay` schema and exposes both HTTP/JSON
and gRPC; the gateway is the public entry point.

## Database

Apply the migrations with the table owner before starting the service:

```powershell
psql $env:DATABASE_URL -f migrations/001_estay.sql
psql $env:DATABASE_URL -f migrations/002_host_merchant.sql
psql $env:DATABASE_URL -f migrations/003_estay_payments.sql
```

Then apply `infra/db/contracts.sql` so the `ehub_estay` role can reach the schema.
The runtime role must use `search_path=estay` (the contract sets it). The service
does not read or write the monolith's legacy `properties` tables.

`001_estay.sql` requires `btree_gist` for the `bookings_no_overlap` exclusion
constraint and seeds 23 amenities. `002_host_merchant.sql` adds the nullable
`estay.hosts.merchant_id` link. It is a soft cross-service id, not a foreign key:
merchant verification and capabilities remain owned by `merchant-service`.

## Configuration

- `DATABASE_URL` - required, e.g.
  `postgres://ehub_estay:ehub-dev-estay@localhost:5432/ehub_db?sslmode=disable`.
- `JWT_SECRET` - the shared HS256 session key; change the development default
  outside development.
- `PORT` - HTTP port, default `9007`.
- `GRPC_PORT` - gRPC port, default `9107`.
- `GO_ENV` - `development` by default; non-development rejects the development
  JWT secret.
- `ESTAY_SERVICE_FEE_PERCENT` - platform fee on the nightly subtotal, default `5`.
  Values outside 0-100 fall back to 5.
- `MERCHANT_GRPC_ADDR` - merchant registry address, e.g.
  `merchant-service:9108`. It is optional only in development; outside
  development the process refuses to start without it. When it is absent in
  development, linking and publishing fail closed with an approval error.
- `MERCHANT_TIMEOUT_SECONDS` - timeout for merchant ownership/approval calls,
  default `3`.
- `WALLET_GRPC_ADDR` - wallet service gRPC address, default `localhost:9102`.
- `BOOKING_HOLD_MINUTES` - guest payment window after host confirmation,
  default `15`.

## API

Every route is also reachable through the gateway under `/api/v1/gateway/estay`.
The direct surface is under `/api/v1/estay`.

Public:

- `GET /amenities`
- `GET /listings?query=&city=&country=&host_id=&guests=&bedrooms=&beds=&bathrooms=&min_price=&max_price=&property_type=&check_in=&check_out=&instant_book=&amenity_keys=&lat=&lng=&radius_km=&sort=&limit=&offset=`
  - `query` searches destination text and host name. `amenity_keys` is repeatable
    and requires every key. `lat`/`lng` + `radius_km` adds a Haversine radius
    filter; `sort=distance` orders by distance from that point (the default is
    newest-first, with `price_asc`, `price_desc` and `rating` also supported).
- `GET /listings/:id`
- `GET /listings/:id/availability?from=&to=`
- `GET /listings/:id/quote?check_in=&check_out=&guests=` — the same server-priced
  KES total used by `POST /bookings`, available before sign-in. The gRPC method
  is one of the public methods exempted from the session interceptor.

Host (session required):

- `GET`/`PUT /host/profile`
- `PUT /host/merchant` with `{"merchant_id":"..."}` to link an owned vendor
  store; send `{"merchant_id":""}` to unlink it
- `GET`/`POST /host/listings`
- `GET`/`PUT /host/listings/:id`
- `POST /host/listings/:id/status`
- `POST /host/listings/:id/photos`; `DELETE /host/listings/:id/photos/:photoID`
- `POST /host/listings/:id/cover`
- `PUT /host/listings/:id/amenities`
- `GET /host/listings/:id/calendar`; `POST /host/listings/:id/blocks`;
  `DELETE /host/listings/:id/blocks/:blockID`
- `GET /host/bookings`; `POST /host/bookings/:id/confirm`;
  `POST /host/bookings/:id/decline`

Guest (session required):

- `POST /bookings`
- `GET /bookings`; `GET /bookings/:id`
- `POST /bookings/:id/pay` - wallet payment after host confirmation (or
  immediately for instant-book listings).
- `POST /bookings/:id/cancel`

Create/update HTTP bodies wrap the listing as `{"input": {...}}`. Booking totals
are computed server-side in KES: `nightly_price * nights + cleaning_fee +
service_fee`. The client never supplies a price.

## Host onboarding and the publish gate

A host workspace may be linked to exactly one merchant store. Linking is allowed
while the store is still pending so the host can prepare drafts. The link is
validated against `merchant-service` using the caller's forwarded session; a
host cannot link a store owned by somebody else.

Publishing is the approval boundary. `SetListingStatus(..., "published")` first
checks the listing content, then re-reads the live merchant record and requires:

- the store is owned by the caller;
- `verification_status = "approved"`;
- `is_active = true`;
- the store has an `estay` capability whose status is `active`.

The service checks this live rather than trusting a snapshot written at link
time, so a suspended store cannot publish again. A missing merchant registry,
missing session token, missing link, pending verification, inactive store, or
pending/suspended/missing capability fails with `ErrNotApproved` (gRPC
`PermissionDenied`, HTTP 403). Unlinking is refused with `ErrConflict` while any
listing is published.

## Lifecycle rules

- Listings: `draft -> published -> paused -> archived`. Publishing needs a street
  address, city, coordinates, a positive nightly price, at least one photo with
  an absolute `http(s)` URL, and the approved vendor store described above.
- Bookings: `pending -> confirmed -> completed`, with `declined`, `cancelled`
  and `expired` alternatives. The host still confirms or declines requests;
  guests pay confirmed bookings from their wallet before the payment deadline.
  Cancellation is available before check-in only for unpaid bookings; paid-stay
  refunds are not implemented.
- Overlap is refused by both the service and the database. The GiST exclusion
  constraint covers pending/confirmed rows over
  `daterange(check_in, check_out, '[)')`; host blackout blocks are checked in the
  same path.

## Development checks

```powershell
gofmt -w .
go test ./...
go vet ./...
go build ./...
```
