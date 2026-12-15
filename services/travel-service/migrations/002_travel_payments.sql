-- Wallet-backed payment state for scheduled travel bookings.
-- Idempotent: safe to re-run.

ALTER TABLE travel.bookings
    ADD COLUMN IF NOT EXISTS payment_status TEXT NOT NULL DEFAULT 'unpaid',
    ADD COLUMN IF NOT EXISTS payment_transaction_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paid_at TIMESTAMPTZ;

ALTER TABLE travel.bookings
    DROP CONSTRAINT IF EXISTS bookings_payment_status_check;
ALTER TABLE travel.bookings
    ADD CONSTRAINT bookings_payment_status_check
        CHECK (payment_status IN ('unpaid', 'paid'));

CREATE UNIQUE INDEX IF NOT EXISTS travel_bookings_payment_transaction_uq
    ON travel.bookings (payment_transaction_id)
    WHERE payment_transaction_id <> '';

COMMENT ON COLUMN travel.bookings.payment_status IS
    'unpaid until PayBooking debits the guest wallet, then paid.';
COMMENT ON COLUMN travel.bookings.payment_transaction_id IS
    'Wallet transaction that settled this booking; empty while unpaid.';
COMMENT ON TABLE travel.bookings IS
    'Seat bookings: pending rows are expiring unpaid holds; PayBooking debits the wallet and confirms paid bookings.';
