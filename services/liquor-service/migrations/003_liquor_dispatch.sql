-- Courier handoff is an independent lifecycle: failed dispatch never rolls
-- back wallet payment and retrying handoff cannot change payment state.
ALTER TABLE liquor.orders
    ADD COLUMN IF NOT EXISTS dispatch_status TEXT NOT NULL DEFAULT 'pending',
    ADD COLUMN IF NOT EXISTS dispatch_delivery_id TEXT NOT NULL DEFAULT '';

ALTER TABLE liquor.orders DROP CONSTRAINT IF EXISTS liquor_orders_dispatch_status_check;
ALTER TABLE liquor.orders ADD CONSTRAINT liquor_orders_dispatch_status_check
    CHECK (dispatch_status IN ('pending', 'requested', 'failed'));

CREATE INDEX IF NOT EXISTS liquor_orders_dispatch_pending_idx
    ON liquor.orders (updated_at)
    WHERE payment_status = 'paid' AND dispatch_status IN ('pending', 'failed');
