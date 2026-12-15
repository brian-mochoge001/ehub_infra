-- Estay: host profiles, short-stay listings, calendars and bookings.
--
-- Estay is a new service and owns its whole domain from day one, so every table
-- lives in the `estay` schema. It does not read or write the monolith's legacy
-- `properties` / `property_bookings` tables. The service role (`ehub_estay`) is
-- granted only this schema; see infra/db/contracts.sql.
--
-- Money is KES. A booking snapshots the nightly price, cleaning fee and service
-- fee at creation time, so a later listing edit cannot change an existing
-- reservation's total.
--
-- Idempotent: safe to re-run.

CREATE SCHEMA IF NOT EXISTS estay;

-- btree_gist is needed for the booking exclusion constraint: it lets a GiST
-- index combine the listing equality with the date-range overlap.
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE IF NOT EXISTS estay.hosts (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       TEXT NOT NULL UNIQUE,
    display_name  TEXT NOT NULL,
    bio           TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS estay.amenities (
    key       TEXT PRIMARY KEY,
    label     TEXT NOT NULL,
    category  TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS estay.listings (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    host_id        UUID NOT NULL REFERENCES estay.hosts(id) ON DELETE CASCADE,
    title          TEXT NOT NULL,
    summary        TEXT NOT NULL DEFAULT '',
    description    TEXT NOT NULL DEFAULT '',
    property_type  TEXT NOT NULL DEFAULT 'apartment'
        CHECK (property_type IN ('apartment', 'house', 'villa', 'cabin', 'cottage',
                                 'guesthouse', 'hotel', 'lodge', 'loft', 'studio')),
    address_line1  TEXT NOT NULL DEFAULT '',
    address_line2  TEXT NOT NULL DEFAULT '',
    city           TEXT NOT NULL DEFAULT '',
    region         TEXT NOT NULL DEFAULT '',
    country        TEXT NOT NULL DEFAULT 'Kenya',
    postal_code    TEXT NOT NULL DEFAULT '',
    latitude       NUMERIC(9, 6),
    longitude      NUMERIC(9, 6),
    max_guests     INTEGER NOT NULL DEFAULT 1 CHECK (max_guests > 0),
    bedrooms       INTEGER NOT NULL DEFAULT 1 CHECK (bedrooms >= 0),
    beds           INTEGER NOT NULL DEFAULT 1 CHECK (beds > 0),
    bathrooms      NUMERIC(4, 1) NOT NULL DEFAULT 1 CHECK (bathrooms >= 0),
    nightly_price  NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (nightly_price >= 0),
    cleaning_fee   NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (cleaning_fee >= 0),
    currency       TEXT NOT NULL DEFAULT 'KES',
    min_nights     INTEGER NOT NULL DEFAULT 1 CHECK (min_nights > 0),
    max_nights     INTEGER NOT NULL DEFAULT 365 CHECK (max_nights > 0),
    instant_book   BOOLEAN NOT NULL DEFAULT FALSE,
    status         TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'published', 'paused', 'archived')),
    rating         NUMERIC(2, 1) NOT NULL DEFAULT 0 CHECK (rating >= 0 AND rating <= 5),
    review_count   INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    published_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (max_nights >= min_nights)
);

CREATE INDEX IF NOT EXISTS listings_host_idx ON estay.listings (host_id, created_at DESC);
CREATE INDEX IF NOT EXISTS listings_public_idx
    ON estay.listings (status, city, nightly_price)
    WHERE status = 'published';

CREATE TABLE IF NOT EXISTS estay.listing_photos (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id  UUID NOT NULL REFERENCES estay.listings(id) ON DELETE CASCADE,
    url         TEXT NOT NULL,
    caption     TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    is_cover    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS listing_photos_listing_idx
    ON estay.listing_photos (listing_id, sort_order, created_at);
-- At most one cover per listing; a new cover is chosen by clearing the old one
-- in the same transaction.
CREATE UNIQUE INDEX IF NOT EXISTS listing_photos_one_cover_idx
    ON estay.listing_photos (listing_id)
    WHERE is_cover;

CREATE TABLE IF NOT EXISTS estay.listing_amenities (
    listing_id  UUID NOT NULL REFERENCES estay.listings(id) ON DELETE CASCADE,
    amenity_key TEXT NOT NULL REFERENCES estay.amenities(key) ON DELETE CASCADE,
    PRIMARY KEY (listing_id, amenity_key)
);

CREATE TABLE IF NOT EXISTS estay.calendar_blocks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id  UUID NOT NULL REFERENCES estay.listings(id) ON DELETE CASCADE,
    start_date  DATE NOT NULL,
    end_date    DATE NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (end_date > start_date)
);

CREATE INDEX IF NOT EXISTS calendar_blocks_listing_idx
    ON estay.calendar_blocks (listing_id, start_date, end_date);

CREATE TABLE IF NOT EXISTS estay.bookings (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_id    UUID NOT NULL REFERENCES estay.listings(id) ON DELETE CASCADE,
    guest_user_id TEXT NOT NULL,
    check_in      DATE NOT NULL,
    check_out     DATE NOT NULL,
    guests        INTEGER NOT NULL CHECK (guests > 0),
    nights        INTEGER NOT NULL CHECK (nights > 0),
    nightly_price NUMERIC(12, 2) NOT NULL CHECK (nightly_price >= 0),
    subtotal      NUMERIC(12, 2) NOT NULL CHECK (subtotal >= 0),
    cleaning_fee  NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (cleaning_fee >= 0),
    service_fee   NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (service_fee >= 0),
    total_amount  NUMERIC(12, 2) NOT NULL CHECK (total_amount >= 0),
    currency      TEXT NOT NULL DEFAULT 'KES',
    status        TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'confirmed', 'declined', 'cancelled', 'completed')),
    guest_note    TEXT NOT NULL DEFAULT '',
    host_note     TEXT NOT NULL DEFAULT '',
    cancelled_at  TIMESTAMPTZ,
    cancelled_by  TEXT NOT NULL DEFAULT '',
    cancel_reason TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (check_out > check_in)
);

-- A listing cannot have two live reservations for overlapping nights. The
-- database holds this invariant even if two booking requests race; the service
-- also takes an advisory lock so it can reject a blocked range cleanly.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
         WHERE conrelid = 'estay.bookings'::regclass
           AND conname = 'bookings_no_overlap'
    ) THEN
        ALTER TABLE estay.bookings
            ADD CONSTRAINT bookings_no_overlap
            EXCLUDE USING gist (
                listing_id WITH =,
                daterange(check_in, check_out, '[)') WITH &&
            )
            WHERE (status IN ('pending', 'confirmed'));
    END IF;
END;
$$;

CREATE INDEX IF NOT EXISTS bookings_listing_dates_idx
    ON estay.bookings (listing_id, check_in, check_out);
CREATE INDEX IF NOT EXISTS bookings_guest_idx
    ON estay.bookings (guest_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS bookings_status_idx
    ON estay.bookings (status, created_at DESC);

-- Keep updated_at honest for direct SQL edits as well as service writes.
CREATE OR REPLACE FUNCTION estay.touch_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS hosts_touch_updated_at ON estay.hosts;
CREATE TRIGGER hosts_touch_updated_at
    BEFORE UPDATE ON estay.hosts
    FOR EACH ROW EXECUTE FUNCTION estay.touch_updated_at();

DROP TRIGGER IF EXISTS listings_touch_updated_at ON estay.listings;
CREATE TRIGGER listings_touch_updated_at
    BEFORE UPDATE ON estay.listings
    FOR EACH ROW EXECUTE FUNCTION estay.touch_updated_at();

DROP TRIGGER IF EXISTS bookings_touch_updated_at ON estay.bookings;
CREATE TRIGGER bookings_touch_updated_at
    BEFORE UPDATE ON estay.bookings
    FOR EACH ROW EXECUTE FUNCTION estay.touch_updated_at();

-- Amenity catalogue. Keys are stable API values; labels are display strings.
INSERT INTO estay.amenities (key, label, category, sort_order) VALUES
    ('wifi', 'Wi-Fi', 'essentials', 10),
    ('kitchen', 'Kitchen', 'essentials', 20),
    ('hot_water', 'Hot water', 'essentials', 30),
    ('air_conditioning', 'Air conditioning', 'features', 40),
    ('heating', 'Heating', 'features', 50),
    ('washer', 'Washer', 'features', 60),
    ('dryer', 'Dryer', 'features', 70),
    ('tv', 'TV', 'features', 80),
    ('workspace', 'Dedicated workspace', 'features', 90),
    ('parking', 'Free parking', 'features', 100),
    ('pool', 'Pool', 'features', 110),
    ('gym', 'Gym', 'features', 120),
    ('breakfast', 'Breakfast', 'features', 130),
    ('beach_access', 'Beach access', 'location', 140),
    ('fireplace', 'Fireplace', 'features', 150),
    ('bbq_grill', 'BBQ grill', 'features', 160),
    ('ev_charger', 'EV charger', 'features', 170),
    ('pets_allowed', 'Pets allowed', 'house_rules', 180),
    ('smoking_allowed', 'Smoking allowed', 'house_rules', 190),
    ('wheelchair_accessible', 'Wheelchair accessible', 'accessibility', 200),
    ('security_camera', 'Exterior security camera', 'safety', 210),
    ('smoke_alarm', 'Smoke alarm', 'safety', 220),
    ('first_aid_kit', 'First aid kit', 'safety', 230)
ON CONFLICT (key) DO UPDATE
    SET label = EXCLUDED.label,
        category = EXCLUDED.category,
        sort_order = EXCLUDED.sort_order;

COMMENT ON SCHEMA estay IS 'Accommodation (estay) service-owned schema.';
COMMENT ON TABLE estay.hosts IS 'One host profile per platform user; a host may own many listings.';
COMMENT ON TABLE estay.listings IS 'Short-stay property listings. Only published rows are public.';
COMMENT ON TABLE estay.bookings IS 'Stay reservations. Live rows are protected against double booking by bookings_no_overlap.';
COMMENT ON COLUMN estay.bookings.service_fee IS 'Platform fee captured at booking time; the rate lives in estay-service config.';
