-- Wallet-backed payment state for cinema bookings.
-- Idempotent: safe to re-run.

ALTER TABLE cinema.bookings
    ADD COLUMN IF NOT EXISTS payment_status TEXT NOT NULL DEFAULT 'unpaid',
    ADD COLUMN IF NOT EXISTS payment_transaction_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paid_at TIMESTAMPTZ;

ALTER TABLE cinema.bookings
    DROP CONSTRAINT IF EXISTS bookings_payment_status_check;
ALTER TABLE cinema.bookings
    ADD CONSTRAINT bookings_payment_status_check
        CHECK (payment_status IN ('unpaid', 'paid'));

CREATE UNIQUE INDEX IF NOT EXISTS cinema_bookings_payment_transaction_uq
    ON cinema.bookings (payment_transaction_id)
    WHERE payment_transaction_id <> '';

COMMENT ON COLUMN cinema.bookings.payment_status IS
    'unpaid until PayBooking debits the guest wallet, then paid.';
COMMENT ON COLUMN cinema.bookings.payment_transaction_id IS
    'Wallet transaction that settled this booking; empty while unpaid.';
COMMENT ON TABLE cinema.bookings IS
    'Seat bookings: pending rows are expiring unpaid holds; PayBooking debits the wallet and confirms paid bookings.';
