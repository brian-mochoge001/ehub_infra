-- Unpaid grocery checkout holds reserve inventory until payment, cancellation,
-- or expiry. Prices and item names are snapshotted from the service catalogue.

CREATE TABLE IF NOT EXISTS grocery.orders (
    id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                  TEXT NOT NULL,
    store_id                 UUID NOT NULL REFERENCES grocery.stores(id),
    status                   TEXT NOT NULL DEFAULT 'pending_payment'
        CHECK (status IN ('pending_payment', 'paid', 'cancelled', 'expired')),
    payment_status           TEXT NOT NULL DEFAULT 'unpaid'
        CHECK (payment_status IN ('unpaid', 'paid')),
    subtotal_kes             NUMERIC(12, 2) NOT NULL CHECK (subtotal_kes >= 0),
    delivery_fee_kes         NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (delivery_fee_kes >= 0),
    total_kes                NUMERIC(12, 2) NOT NULL CHECK (total_kes >= 0),
    currency                 TEXT NOT NULL DEFAULT 'KES',
    recipient_name           TEXT NOT NULL,
    recipient_phone          TEXT NOT NULL,
    address_line             TEXT NOT NULL,
    city                     TEXT NOT NULL,
    latitude                 DOUBLE PRECISION,
    longitude                DOUBLE PRECISION,
    notes                    TEXT NOT NULL DEFAULT '',
    cancel_reason            TEXT NOT NULL DEFAULT '',
    stock_reserved           BOOLEAN NOT NULL DEFAULT TRUE,
    payment_transaction_id   TEXT NOT NULL DEFAULT '',
    paid_at                  TIMESTAMPTZ,
    expires_at               TIMESTAMPTZ NOT NULL,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT grocery_orders_status_payment_check CHECK (
        (status IN ('pending_payment', 'cancelled', 'expired') AND payment_status = 'unpaid') OR
        (status = 'paid' AND payment_status = 'paid')
    ),
    CONSTRAINT grocery_orders_stock_reservation_check CHECK (
        (status = 'pending_payment' AND stock_reserved) OR
        (status <> 'pending_payment' AND NOT stock_reserved)
    ),
    CONSTRAINT grocery_orders_paid_transaction_check CHECK (
        (payment_status = 'unpaid' AND payment_transaction_id = '' AND paid_at IS NULL) OR
        (payment_status = 'paid' AND payment_transaction_id <> '' AND paid_at IS NOT NULL)
    ),
    CONSTRAINT grocery_orders_location_pair CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL AND
         latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180)
    )
);

CREATE TABLE IF NOT EXISTS grocery.order_items (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id       UUID NOT NULL REFERENCES grocery.orders(id) ON DELETE CASCADE,
    product_id     UUID NOT NULL REFERENCES grocery.products(id),
    name_snapshot  TEXT NOT NULL,
    unit_price_kes NUMERIC(12, 2) NOT NULL CHECK (unit_price_kes >= 0),
    quantity       INTEGER NOT NULL CHECK (quantity > 0),
    line_total_kes NUMERIC(12, 2) NOT NULL CHECK (line_total_kes >= 0)
);

CREATE INDEX IF NOT EXISTS grocery_orders_user_idx
    ON grocery.orders (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS grocery_orders_expiry_idx
    ON grocery.orders (expires_at)
    WHERE status = 'pending_payment';
CREATE UNIQUE INDEX IF NOT EXISTS grocery_orders_payment_transaction_uq
    ON grocery.orders (payment_transaction_id)
    WHERE payment_transaction_id <> '';
CREATE INDEX IF NOT EXISTS grocery_order_items_order_idx
    ON grocery.order_items (order_id);

COMMENT ON TABLE grocery.orders IS
    'Grocery checkouts reserve product stock while pending_payment; wallet settlement commits paid orders.';
COMMENT ON COLUMN grocery.orders.stock_reserved IS
    'True only while the unpaid hold reserves inventory; paid orders have consumed the reserved quantity.';
