CREATE SCHEMA IF NOT EXISTS grocery;

CREATE TABLE IF NOT EXISTS grocery.stores (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id     TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    description     TEXT NOT NULL DEFAULT '',
    address         TEXT NOT NULL DEFAULT '',
    city            TEXT NOT NULL DEFAULT '',
    latitude        DOUBLE PRECISION,
    longitude       DOUBLE PRECISION,
    logo_url        TEXT NOT NULL DEFAULT '',
    banner_url      TEXT NOT NULL DEFAULT '',
    rating          NUMERIC(3, 2) NOT NULL DEFAULT 0 CHECK (rating BETWEEN 0 AND 5),
    review_count    INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    status          TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended', 'closed')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT stores_location_pair CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL AND
         latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180)
    )
);

CREATE INDEX IF NOT EXISTS grocery_stores_discovery_idx
    ON grocery.stores (status, city, name);

CREATE TABLE IF NOT EXISTS grocery.products (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id        UUID NOT NULL REFERENCES grocery.stores(id) ON DELETE CASCADE,
    name            TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    description     TEXT NOT NULL DEFAULT '',
    price_kes       NUMERIC(12, 2) NOT NULL CHECK (price_kes > 0),
    currency        TEXT NOT NULL DEFAULT 'KES',
    image_url       TEXT NOT NULL DEFAULT '',
    unit            TEXT NOT NULL DEFAULT '',
    stock_quantity  INTEGER NOT NULL DEFAULT 0 CHECK (stock_quantity >= 0),
    category        TEXT NOT NULL DEFAULT '',
    is_available    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS grocery_products_store_idx
    ON grocery.products (store_id, is_available, category);
CREATE INDEX IF NOT EXISTS grocery_products_name_idx
    ON grocery.products (lower(name));

COMMENT ON SCHEMA grocery IS 'Grocery service-owned store and product catalogue.';
