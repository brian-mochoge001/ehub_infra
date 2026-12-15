# Wallet Service

Go wallet service with PostgreSQL-backed balances, transaction idempotency, payout reservations, balance snapshots, balanced debit/credit journal lines, and Safaricom Daraja STK Push/B2C integration.

## Database

Apply the wallet-owned schema once against the service database before starting the API:

```powershell
psql $env:DATABASE_URL -f migrations/001_wallet.sql
```

The service checks for `wallet_accounts` at startup. Do not point this service at the legacy eHubGo database schema without reviewing ownership and migration strategy first.

## Configuration

Required for normal service operation:

- `DATABASE_URL`: PostgreSQL connection URL.
- `JWT_SECRET`: the same HS256 key used by the auth service; change the development default outside development.
- `PORT`: HTTP port; defaults to `9002`.
- `GRPC_PORT`: gRPC port; defaults to `9102`.

Required to initiate Daraja transactions:

- `DARAJA_CONSUMER_KEY` and `DARAJA_CONSUMER_SECRET`.
- `DARAJA_SHORTCODE` and `DARAJA_PASSKEY` for STK Push.
- `DARAJA_INITIATOR_NAME` and `DARAJA_SECURITY_CREDENTIAL` for B2C.
- `DARAJA_CALLBACK_TOKEN`: a random secret of at least 32 characters.
- `DARAJA_CALLBACK_URL`: public HTTPS URL for `/api/v1/wallet/daraja/stk/callback`.
- `DARAJA_RESULT_URL`: public HTTPS URL for `/api/v1/wallet/daraja/b2c/result`.
- `DARAJA_TIMEOUT_URL`: public HTTPS URL for `/api/v1/wallet/daraja/b2c/timeout`.
- `DARAJA_BASE_URL`: defaults to the Daraja sandbox URL; use the production URL only with approved production credentials.

The service appends `?token=...` to callback URLs and requires the same token on incoming requests. Ensure proxy/access logs redact query strings. Network-level source allowlisting and independent provider reconciliation should also be enabled before production use.

## API

User routes require the eHub session JWT in `Authorization: Bearer <token>` (the `session_token` cookie is also accepted). The authenticated `user_id` is taken from the token, never from request JSON.

- `POST /api/v1/wallet/accounts`
- `GET /api/v1/wallet/balance`
- `GET /api/v1/wallet/transactions?limit=50&offset=0`
- `POST /api/v1/wallet/topup/init` with `phone_number`, `amount`, and `idempotency_key`.
- `POST /api/v1/wallet/payout/request` with `phone_number`, `amount`, and `idempotency_key`.

M-Pesa amounts must be whole KES. Phone numbers must be Kenyan international mobile format (`2547...` or `2541...`). A payout reduces available balance and reserves the funds until Daraja returns a final result. Timeout callbacks are recorded but do not settle or release funds automatically.

## Development Checks

```powershell
gofmt -w .
go test ./...
go vet ./...
```

This service currently requires operational reconciliation for ambiguous Daraja timeouts or a crash between persisting a pending transaction and recording the provider response. Do not treat the current callback flow as a substitute for Safaricom production approval, network allowlisting, reconciliation jobs, and financial control reviews.
