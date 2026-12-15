-- eLiquor catalogue and checkout orders.
--
-- Orders start as `pending_payment` only after identity-service confirms an
-- approved, 18+ national-ID verification. Stock is held for a short window and
-- released by cancellation/expiry. Follow-on migrations add wallet payment and
-- the independent dispatch handoff state.
--
-- Prices are KES and are always copied from the server-side product row; the
-- client never supplies a price. Idempotent: safe to re-apply.

CREATE SCHEMA IF NOT EXISTS liquor;

CREATE TABLE IF NOT EXISTS liquor.categories (
    id          TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    -- wine | spirits | beer | ready_to_drink | mixers
    group_name  TEXT NOT NULL,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS liquor.stores (
    id          TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    -- Optional link to merchant-service once merchant self-service is wired.
    merchant_id TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    address     TEXT NOT NULL,
    city        TEXT NOT NULL,
    phone       TEXT NOT NULL DEFAULT '',
    latitude    DOUBLE PRECISION,
    longitude   DOUBLE PRECISION,
    image_url   TEXT NOT NULL DEFAULT '',
    -- draft | active | suspended | closed
    status      TEXT NOT NULL DEFAULT 'active',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT liquor_stores_status_check
        CHECK (status IN ('draft', 'active', 'suspended', 'closed'))
);

CREATE INDEX IF NOT EXISTS liquor_stores_city_idx
    ON liquor.stores (city, status);

CREATE TABLE IF NOT EXISTS liquor.products (
    id              TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    store_id        TEXT NOT NULL REFERENCES liquor.stores(id) ON DELETE CASCADE,
    category_id     TEXT NOT NULL REFERENCES liquor.categories(id),
    name            TEXT NOT NULL,
    brand           TEXT NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    volume_ml       INTEGER NOT NULL DEFAULT 0,
    abv             NUMERIC(4, 1),
    price_kes       NUMERIC(12, 2) NOT NULL,
    currency        TEXT NOT NULL DEFAULT 'KES',
    stock_quantity  INTEGER NOT NULL DEFAULT 0,
    image_url       TEXT NOT NULL DEFAULT '',
    -- draft | active | archived
    status          TEXT NOT NULL DEFAULT 'active',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT liquor_products_price_check CHECK (price_kes > 0),
    CONSTRAINT liquor_products_stock_check CHECK (stock_quantity >= 0),
    CONSTRAINT liquor_products_volume_check CHECK (volume_ml >= 0),
    CONSTRAINT liquor_products_abv_check CHECK (abv IS NULL OR (abv >= 0 AND abv <= 100)),
    CONSTRAINT liquor_products_status_check
        CHECK (status IN ('draft', 'active', 'archived'))
);

CREATE INDEX IF NOT EXISTS liquor_products_store_idx
    ON liquor.products (store_id, status);

CREATE INDEX IF NOT EXISTS liquor_products_category_idx
    ON liquor.products (category_id, status);

CREATE TABLE IF NOT EXISTS liquor.orders (
    id                       TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    user_id                  TEXT NOT NULL,
    store_id                 TEXT NOT NULL REFERENCES liquor.stores(id),
    -- pending_payment | cancelled | expired
    status                   TEXT NOT NULL DEFAULT 'pending_payment',
    payment_status           TEXT NOT NULL DEFAULT 'unpaid',
    subtotal_kes             NUMERIC(12, 2) NOT NULL,
    delivery_fee_kes         NUMERIC(12, 2) NOT NULL DEFAULT 0,
    total_kes                NUMERIC(12, 2) NOT NULL,
    currency                 TEXT NOT NULL DEFAULT 'KES',
    recipient_name           TEXT NOT NULL,
    recipient_phone          TEXT NOT NULL,
    address_line             TEXT NOT NULL,
    city                     TEXT NOT NULL,
    latitude                 DOUBLE PRECISION,
    longitude                DOUBLE PRECISION,
    notes                    TEXT NOT NULL DEFAULT '',
    -- Snapshot of the identity verification that authorized this order.
    identity_verification_id TEXT NOT NULL,
    cancel_reason            TEXT NOT NULL DEFAULT '',
    expires_at               TIMESTAMPTZ NOT NULL,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT liquor_orders_status_check
        CHECK (status IN ('pending_payment', 'cancelled', 'expired')),
    CONSTRAINT liquor_orders_payment_status_check
        CHECK (payment_status IN ('unpaid', 'paid')),
    CONSTRAINT liquor_orders_amounts_check
        CHECK (subtotal_kes >= 0 AND delivery_fee_kes >= 0 AND total_kes >= 0)
);

CREATE INDEX IF NOT EXISTS liquor_orders_user_idx
    ON liquor.orders (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS liquor_orders_expiry_idx
    ON liquor.orders (expires_at)
    WHERE status = 'pending_payment';

CREATE TABLE IF NOT EXISTS liquor.order_items (
    id             TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    order_id       TEXT NOT NULL REFERENCES liquor.orders(id) ON DELETE CASCADE,
    product_id     TEXT NOT NULL REFERENCES liquor.products(id),
    name_snapshot  TEXT NOT NULL,
    brand_snapshot TEXT NOT NULL DEFAULT '',
    unit_price_kes NUMERIC(12, 2) NOT NULL,
    quantity       INTEGER NOT NULL,
    line_total_kes NUMERIC(12, 2) NOT NULL,
    CONSTRAINT liquor_order_items_quantity_check CHECK (quantity > 0),
    CONSTRAINT liquor_order_items_amounts_check
        CHECK (unit_price_kes >= 0 AND line_total_kes >= 0)
);

CREATE INDEX IF NOT EXISTS liquor_order_items_order_idx
    ON liquor.order_items (order_id);

-- Category seed. Slugs are stable identifiers used by the admin product API.
INSERT INTO liquor.categories (slug, name, group_name, sort_order)
VALUES
    ('red-wine',       'Red Wine',       'wine',            10),
    ('white-wine',     'White Wine',     'wine',            20),
    ('rose-wine',      'Rosé Wine',      'wine',            30),
    ('sparkling-wine', 'Sparkling Wine', 'wine',            40),
    ('whisky',         'Whisky',         'spirits',         50),
    ('cognac',         'Cognac',         'spirits',         60),
    ('brandy',         'Brandy',         'spirits',         70),
    ('gin',            'Gin',            'spirits',         80),
    ('vodka',          'Vodka',          'spirits',         90),
    ('rum',            'Rum',            'spirits',        100),
    ('tequila',        'Tequila',        'spirits',        110),
    ('liqueur',        'Liqueur',        'spirits',        120),
    ('beer',           'Beer',           'beer',           130),
    ('cider',          'Cider',          'beer',           140),
    ('ready-to-drink', 'Ready to Drink', 'ready_to_drink', 150),
    ('mixers',         'Mixers',         'mixers',         160)
ON CONFLICT (slug) DO NOTHING;

COMMENT ON TABLE liquor.orders IS
    'eLiquor orders. New orders hold stock unpaid; later migrations add wallet payment and dispatch handoff.';
COMMENT ON COLUMN liquor.orders.payment_status IS
    'unpaid until wallet payment succeeds.';
