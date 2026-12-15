# Cinema Service

Go cinema service for the eHub ecosystem: a public film/venue/showtime
catalogue, live seat maps, and authenticated wallet-paid bookings. It owns the
isolated `cinema` schema and exposes both HTTP/JSON and gRPC; the gateway is the
app-facing entry point.

## Database

Apply all migrations with the table owner before starting the service:

```powershell
psql $env:DATABASE_URL -f migrations/001_cinema.sql
psql $env:DATABASE_URL -f migrations/002_row_seat_counts.sql
psql $env:DATABASE_URL -f migrations/003_cinema_payments.sql
```

Then apply `infra/db/contracts.sql` so the `ehub_cinema` role can reach the
schema. The runtime role must use `search_path=cinema` (the contract sets it).
The service does not read or write the monolith's legacy cinema tables.

The migrations are mounted in Compose after the merchant migrations and before
`16_contracts.sql`.

## Configuration

- `DATABASE_URL` - required, e.g.
  `postgres://ehub_cinema:ehub-dev-cinema@localhost:5432/ehub_db?sslmode=disable`.
- `JWT_SECRET` - shared HS256 session key; change the development default outside
  development.
- `PORT` - HTTP port, default `9009`.
- `GRPC_PORT` - gRPC port, default `9109`.
- `GO_ENV` - `development` by default; non-development rejects the development
  JWT secret.
- `BOOKING_HOLD_MINUTES` - unpaid hold window, default `15`. Values outside 1-60
  fall back to 15.
- `WALLET_GRPC_ADDR` - wallet service gRPC address, default `localhost:9102`.

## API

Every route is also reachable through the gateway under
`/api/v1/gateway/cinema`. The direct surface is under `/api/v1/cinema`.

Public:

- `GET /movies?status=&query=&limit=&offset=` - `status` is `now_playing`,
  `coming_soon` or `archived`; an empty status hides archived films.
- `GET /movies/:id`
- `GET /cinemas?city=&query=&limit=&offset=`
- `GET /showtimes?movie_id=&cinema_id=&city=&from=&to=&limit=&offset=` -
  `from`/`to` are RFC3339 timestamps. The default window is now through fourteen
  days ahead.
- `GET /showtimes/:id/seats` - returns the showtime and every seat with
  `available`, `held` or `booked` status.

Guest (session required):

- `POST /bookings` with
  `{"showtime_id":"...","seat_codes":["A1","A2"],"guest_note":"..."}`.
- `GET /bookings?status=&limit=&offset=`
- `GET /bookings/:id`
- `POST /bookings/:id/pay` - debit the caller's wallet and confirm the booking.
- `POST /bookings/:id/cancel` with optional `{"reason":"..."}`.

Admin (`admin` or `executive_admin` at the gateway and in gRPC):

- `POST /admin/movies`
- `POST /admin/cinemas`
- `POST /admin/showtimes`

The gateway admin routes are `POST /api/v1/gateway/admin/cinema/movies`,
`.../cinemas` and `.../showtimes`.

All money is KES. The client never supplies a price; the service snapshots the
showtime's `price_kes` into the booking and every seat.

## Booking lifecycle

A booking is created as `pending` with an `expires_at` hold window. It reserves
its seats without charging the wallet. `PayBooking` debits the guest wallet and
atomically marks the booking `confirmed`; retries use the booking ID as the
wallet idempotency key. The reaper releases expired unpaid holds every minute.

- `pending` - unpaid hold; seats show as `held`.
- `confirmed` - wallet payment completed; the transaction ID and paid timestamp
  are returned with the booking.
- `cancelled` / `expired` - seats are released with `released_at` and can be
  rebooked.

The service locks the showtime row while claiming seats, and a partial unique
index (`booking_seats_active_unique`) makes a double claim impossible even under
concurrency. A released row remains for audit; it is never hard-deleted.

Refunds, ticket QR codes, cinema staff/merchant management and seat pricing
tiers are not implemented. Cancellation remains limited to unpaid holds.

## Development checks

```powershell
gofmt -w .
go test ./...
go vet ./...
go build ./...
```
