-- Scheduled bus and flight schedules, provider-defined seats and unpaid holds.
-- The travel service owns every object in this schema.

CREATE SCHEMA IF NOT EXISTS travel;

CREATE TABLE IF NOT EXISTS travel.trips (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    mode           TEXT NOT NULL CHECK (mode IN ('bus', 'flight')),
    provider_id    TEXT NOT NULL CHECK (length(btrim(provider_id)) BETWEEN 1 AND 160),
    provider_name  TEXT NOT NULL CHECK (length(btrim(provider_name)) BETWEEN 1 AND 160),
    origin         TEXT NOT NULL CHECK (length(btrim(origin)) BETWEEN 1 AND 160),
    destination    TEXT NOT NULL CHECK (length(btrim(destination)) BETWEEN 1 AND 160),
    departure_at   TIMESTAMPTZ NOT NULL,
    arrival_at     TIMESTAMPTZ NOT NULL,
    vehicle_name   TEXT NOT NULL DEFAULT '',
    currency       TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    status         TEXT NOT NULL DEFAULT 'scheduled'
        CHECK (status IN ('scheduled', 'cancelled')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (lower(btrim(origin)) <> lower(btrim(destination))),
    CHECK (arrival_at > departure_at)
);

CREATE INDEX IF NOT EXISTS trips_search_idx
    ON travel.trips (mode, departure_at, origin, destination)
    WHERE status = 'scheduled';
CREATE INDEX IF NOT EXISTS trips_provider_idx
    ON travel.trips (provider_id, departure_at DESC);

CREATE TABLE IF NOT EXISTS travel.trip_seats (
    trip_id          UUID NOT NULL REFERENCES travel.trips(id) ON DELETE RESTRICT,
    seat_code        TEXT NOT NULL CHECK (length(btrim(seat_code)) BETWEEN 1 AND 8),
    row_label        TEXT NOT NULL CHECK (length(btrim(row_label)) BETWEEN 1 AND 8),
    seat_number      INTEGER NOT NULL CHECK (seat_number BETWEEN 1 AND 100),
    column_number    INTEGER NOT NULL CHECK (column_number BETWEEN 1 AND 100),
    seat_type        TEXT NOT NULL CHECK (length(btrim(seat_type)) BETWEEN 1 AND 40),
    fare_tier_key    TEXT NOT NULL CHECK (length(btrim(fare_tier_key)) BETWEEN 1 AND 40),
    fare_tier_name   TEXT NOT NULL CHECK (length(btrim(fare_tier_name)) BETWEEN 1 AND 80),
    price            NUMERIC(12, 2) NOT NULL CHECK (price > 0),
    is_window        BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (trip_id, seat_code),
    UNIQUE (trip_id, row_label, seat_number)
);

CREATE INDEX IF NOT EXISTS trip_seats_tier_idx
    ON travel.trip_seats (trip_id, fare_tier_key, price);

CREATE TABLE IF NOT EXISTS travel.bookings (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          TEXT NOT NULL,
    trip_id          UUID NOT NULL REFERENCES travel.trips(id) ON DELETE RESTRICT,
    passenger_count  INTEGER NOT NULL CHECK (passenger_count BETWEEN 1 AND 10),
    status           TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'confirmed', 'cancelled', 'expired')),
    total_amount     NUMERIC(12, 2) NOT NULL CHECK (total_amount > 0),
    currency         TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    expires_at       TIMESTAMPTZ NOT NULL,
    cancelled_at     TIMESTAMPTZ,
    cancel_reason    TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT bookings_id_trip_unique UNIQUE (id, trip_id)
);

CREATE INDEX IF NOT EXISTS bookings_user_idx
    ON travel.bookings (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS bookings_trip_idx
    ON travel.bookings (trip_id, status, expires_at);
CREATE INDEX IF NOT EXISTS bookings_pending_expiry_idx
    ON travel.bookings (expires_at)
    WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS travel.booking_seats (
    booking_id      UUID NOT NULL,
    trip_id         UUID NOT NULL,
    seat_code       TEXT NOT NULL,
    seat_type       TEXT NOT NULL,
    fare_tier_key   TEXT NOT NULL,
    fare_tier_name  TEXT NOT NULL,
    price           NUMERIC(12, 2) NOT NULL CHECK (price > 0),
    released_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (booking_id, seat_code),
    CONSTRAINT booking_seats_booking_trip_fk
        FOREIGN KEY (booking_id, trip_id)
        REFERENCES travel.bookings (id, trip_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS booking_seats_active_unique
    ON travel.booking_seats (trip_id, seat_code)
    WHERE released_at IS NULL;
CREATE INDEX IF NOT EXISTS booking_seats_trip_idx
    ON travel.booking_seats (trip_id, released_at);

COMMENT ON SCHEMA travel IS 'Scheduled travel service-owned schema.';
COMMENT ON TABLE travel.trips IS 'Fixed-schedule provider trips; no dispatch or H3 routing.';
COMMENT ON TABLE travel.trip_seats IS 'Provider-supplied seat layout, fare tier and server-authoritative seat price.';
COMMENT ON TABLE travel.bookings IS 'Pending unpaid seat holds. Payment confirmation is not implemented.';
COMMENT ON TABLE travel.booking_seats IS 'Seat claims retained for audit and released by cancellation or expiry.';
