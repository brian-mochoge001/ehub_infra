CREATE SCHEMA IF NOT EXISTS food;

ALTER TABLE food.menu_items
    ADD COLUMN IF NOT EXISTS stock_quantity INTEGER NOT NULL DEFAULT 0;

ALTER TABLE food.menu_items
    DROP CONSTRAINT IF EXISTS food_menu_items_stock_quantity_check;
ALTER TABLE food.menu_items
    ADD CONSTRAINT food_menu_items_stock_quantity_check CHECK (stock_quantity >= 0);

CREATE TABLE IF NOT EXISTS food.orders (
    id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                  TEXT NOT NULL,
    restaurant_id            UUID NOT NULL REFERENCES food.restaurants(id),
    merchant_id              TEXT NOT NULL DEFAULT '',
    pickup_latitude          DOUBLE PRECISION NOT NULL,
    pickup_longitude         DOUBLE PRECISION NOT NULL,
    status                   TEXT NOT NULL DEFAULT 'pending_payment'
        CHECK (status IN ('pending_payment', 'paid', 'cancelled', 'expired')),
    payment_status           TEXT NOT NULL DEFAULT 'unpaid'
        CHECK (payment_status IN ('unpaid', 'paid')),
    subtotal_kes             NUMERIC(12, 2) NOT NULL CHECK (subtotal_kes >= 0),
    delivery_fee_kes         NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (delivery_fee_kes >= 0),
    total_kes                NUMERIC(12, 2) NOT NULL CHECK (total_kes >= 0),
    currency                 TEXT NOT NULL DEFAULT 'KES',
    delivery_address         TEXT NOT NULL,
    delivery_city            TEXT NOT NULL DEFAULT '',
    delivery_latitude        DOUBLE PRECISION NOT NULL,
    delivery_longitude       DOUBLE PRECISION NOT NULL,
    notes                    TEXT NOT NULL DEFAULT '',
    payment_transaction_id   TEXT NOT NULL DEFAULT '',
    dispatch_status          TEXT NOT NULL DEFAULT 'not_requested'
        CHECK (dispatch_status IN ('not_requested', 'pending', 'requested', 'failed')),
    dispatch_delivery_id     TEXT NOT NULL DEFAULT '',
    dispatch_error           TEXT NOT NULL DEFAULT '',
    cancel_reason            TEXT NOT NULL DEFAULT '',
    paid_at                  TIMESTAMPTZ,
    expires_at               TIMESTAMPTZ NOT NULL,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT food_orders_delivery_location_check
        CHECK (delivery_latitude BETWEEN -90 AND 90 AND delivery_longitude BETWEEN -180 AND 180),
    CONSTRAINT food_orders_pickup_location_check
        CHECK (pickup_latitude BETWEEN -90 AND 90 AND pickup_longitude BETWEEN -180 AND 180)
);

CREATE INDEX IF NOT EXISTS food_orders_user_idx
    ON food.orders (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS food_orders_expiry_idx
    ON food.orders (expires_at)
    WHERE status = 'pending_payment';
CREATE UNIQUE INDEX IF NOT EXISTS food_orders_payment_transaction_uq
    ON food.orders (payment_transaction_id)
    WHERE payment_transaction_id <> '';

CREATE TABLE IF NOT EXISTS food.order_items (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id       UUID NOT NULL REFERENCES food.orders(id) ON DELETE CASCADE,
    menu_item_id   UUID NOT NULL REFERENCES food.menu_items(id),
    name_snapshot  TEXT NOT NULL,
    unit_price_kes NUMERIC(12, 2) NOT NULL CHECK (unit_price_kes >= 0),
    quantity       INTEGER NOT NULL CHECK (quantity > 0),
    line_total_kes NUMERIC(12, 2) NOT NULL CHECK (line_total_kes >= 0)
);

CREATE INDEX IF NOT EXISTS food_order_items_order_idx
    ON food.order_items (order_id);

COMMENT ON TABLE food.orders IS
    'Food checkout orders hold menu stock unpaid; wallet payment settles the order before dispatch handoff.';
