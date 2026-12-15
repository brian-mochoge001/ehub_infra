# Scheduled Travel Service

Go service for fixed-schedule bus and flight trips, provider seat layouts,
booking holds and wallet-backed payments. It owns the isolated `travel` schema.

## Booking payment lifecycle

`CreateBooking` reserves server-priced seats as an unpaid `pending` hold.
`PayBooking` debits the authenticated guest wallet using the booking ID as a
stable idempotency key, records the wallet transaction ID, and marks the
booking `confirmed`. The configured hold window expires and releases unpaid
seats. Cancellation remains available only before payment; refunds are not
implemented.

## Configuration

- `DATABASE_URL` - required travel-schema database URL.
- `WALLET_GRPC_ADDR` - wallet service address, default `localhost:9102`.
- `BOOKING_HOLD_MINUTES` - pending-seat hold window, default `15`.
- `JWT_SECRET` - shared session signing secret.
- `PORT` / `GRPC_PORT` - HTTP health and gRPC listeners, defaults `9013` / `9113`.

Apply `migrations/001_travel.sql`, then `migrations/002_travel_payments.sql`,
before applying `infra/db/contracts.sql` and starting the service.
