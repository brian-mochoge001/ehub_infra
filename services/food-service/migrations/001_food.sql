CREATE SCHEMA IF NOT EXISTS food;

CREATE TABLE IF NOT EXISTS food.restaurants (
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
    CONSTRAINT restaurants_location_pair CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL AND
         latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180)
    )
);

CREATE INDEX IF NOT EXISTS restaurants_discovery_idx
    ON food.restaurants (status, city, name);

CREATE TABLE IF NOT EXISTS food.menu_items (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    restaurant_id   UUID NOT NULL REFERENCES food.restaurants(id) ON DELETE CASCADE,
    name            TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    description     TEXT NOT NULL DEFAULT '',
    price_kes       NUMERIC(12, 2) NOT NULL CHECK (price_kes > 0),
    currency        TEXT NOT NULL DEFAULT 'KES',
    category        TEXT NOT NULL DEFAULT '',
    image_urls      TEXT[] NOT NULL DEFAULT '{}',
    is_available    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS food_menu_items_restaurant_idx
    ON food.menu_items (restaurant_id, is_available, category);
CREATE INDEX IF NOT EXISTS food_menu_items_name_idx
    ON food.menu_items (lower(name));

COMMENT ON SCHEMA food IS 'Food service-owned restaurant and menu catalogue.';
