-- Wallet-backed payment fields for eLiquor orders. An order still starts as an
-- unpaid stock hold; PayOrder debits the customer's wallet and only then moves
-- the order to `paid`. Dispatch is requested after that payment commits. Additive and
-- safe to re-apply.

ALTER TABLE liquor.orders
    ADD COLUMN IF NOT EXISTS payment_transaction_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paid_at TIMESTAMPTZ;

ALTER TABLE liquor.orders DROP CONSTRAINT IF EXISTS liquor_orders_status_check;
ALTER TABLE liquor.orders ADD CONSTRAINT liquor_orders_status_check
    CHECK (status IN ('pending_payment', 'paid', 'cancelled', 'expired'));

-- One wallet transaction can settle at most one order. The partial index keeps
-- every unpaid/cancelled draft (empty transaction id) out of the uniqueness
-- constraint.
CREATE UNIQUE INDEX IF NOT EXISTS liquor_orders_payment_transaction_uq
    ON liquor.orders(payment_transaction_id)
    WHERE payment_transaction_id <> '';

CREATE INDEX IF NOT EXISTS liquor_orders_paid_idx
    ON liquor.orders(paid_at DESC)
    WHERE status = 'paid';

COMMENT ON TABLE liquor.orders IS
    'eLiquor orders. Drafts hold stock unpaid; wallet payment moves them to paid.';
COMMENT ON COLUMN liquor.orders.payment_status IS
    'unpaid until PayOrder debits the customer wallet, then paid.';
COMMENT ON COLUMN liquor.orders.payment_transaction_id IS
    'wallet.wallet_transactions.id that settled this order; empty while unpaid.';
COMMENT ON COLUMN liquor.orders.paid_at IS
    'When the wallet debit and order-paid transition committed.';
