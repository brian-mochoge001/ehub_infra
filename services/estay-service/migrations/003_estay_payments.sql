-- Wallet payment state and an explicit guest payment window for confirmed
-- bookings. Host confirmation and decline remain independent transitions.
-- Idempotent: safe to re-run.

ALTER TABLE estay.bookings
    ADD COLUMN IF NOT EXISTS payment_status TEXT NOT NULL DEFAULT 'unpaid',
    ADD COLUMN IF NOT EXISTS payment_transaction_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paid_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS payment_expires_at TIMESTAMPTZ;

ALTER TABLE estay.bookings
    DROP CONSTRAINT IF EXISTS bookings_status_check;
ALTER TABLE estay.bookings
    ADD CONSTRAINT bookings_status_check
        CHECK (status IN ('pending', 'confirmed', 'declined', 'cancelled', 'completed', 'expired'));

ALTER TABLE estay.bookings
    DROP CONSTRAINT IF EXISTS bookings_payment_status_check;
ALTER TABLE estay.bookings
    ADD CONSTRAINT bookings_payment_status_check
        CHECK (payment_status IN ('unpaid', 'paid'));

UPDATE estay.bookings
   SET payment_expires_at = check_in::timestamp AT TIME ZONE 'UTC'
 WHERE status = 'confirmed'
   AND payment_status = 'unpaid'
   AND payment_expires_at IS NULL;

CREATE INDEX IF NOT EXISTS estay_bookings_payment_expiry_idx
    ON estay.bookings (payment_expires_at)
    WHERE status = 'confirmed' AND payment_status = 'unpaid';
CREATE UNIQUE INDEX IF NOT EXISTS estay_bookings_payment_transaction_uq
    ON estay.bookings (payment_transaction_id)
    WHERE payment_transaction_id <> '';

COMMENT ON COLUMN estay.bookings.payment_status IS
    'unpaid until PayBooking debits the guest wallet, then paid.';
COMMENT ON COLUMN estay.bookings.payment_transaction_id IS
    'Wallet transaction that settled this booking; empty while unpaid.';
COMMENT ON COLUMN estay.bookings.payment_expires_at IS
    'Payment deadline set when a host confirms the stay or instant booking is created.';
