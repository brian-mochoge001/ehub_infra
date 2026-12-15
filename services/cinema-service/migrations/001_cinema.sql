-- Cinema: catalogue, showtimes, seat holds and bookings.
--
-- Cinema is a new service and owns its whole domain from day one, so every
-- table lives in the `cinema` schema. It does not read the monolith's legacy
-- cinema tables. The service role (`ehub_cinema`) is granted only this schema;
-- see infra/db/contracts.sql.
--
-- Money is KES. A booking snapshots the seat price at hold time. A pending
-- booking is an unpaid hold that expires; payment confirmation is a later
-- integration, not part of this migration.
--
-- Idempotent: safe to re-run.

CREATE SCHEMA IF NOT EXISTS cinema;

CREATE TABLE IF NOT EXISTS cinema.movies (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title            TEXT NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 200),
    synopsis         TEXT NOT NULL DEFAULT '',
    genre            TEXT NOT NULL DEFAULT '',
    age_rating       TEXT NOT NULL DEFAULT '',
    duration_minutes INTEGER NOT NULL CHECK (duration_minutes BETWEEN 1 AND 600),
    poster_url       TEXT NOT NULL DEFAULT '',
    trailer_url      TEXT NOT NULL DEFAULT '',
    release_date     DATE,
    status           TEXT NOT NULL DEFAULT 'coming_soon'
        CHECK (status IN ('now_playing', 'coming_soon', 'archived')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS movies_status_idx
    ON cinema.movies (status, release_date DESC, title);

CREATE TABLE IF NOT EXISTS cinema.cinemas (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 160),
    address     TEXT NOT NULL DEFAULT '',
    city        TEXT NOT NULL DEFAULT '',
    latitude    DOUBLE PRECISION NOT NULL DEFAULT 0
        CHECK (latitude BETWEEN -90 AND 90),
    longitude   DOUBLE PRECISION NOT NULL DEFAULT 0
        CHECK (longitude BETWEEN -180 AND 180),
    phone       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS cinemas_city_idx
    ON cinema.cinemas (city, name);

CREATE TABLE IF NOT EXISTS cinema.showtimes (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    movie_id       UUID NOT NULL REFERENCES cinema.movies(id) ON DELETE RESTRICT,
    cinema_id      UUID NOT NULL REFERENCES cinema.cinemas(id) ON DELETE RESTRICT,
    hall_name      TEXT NOT NULL CHECK (length(btrim(hall_name)) BETWEEN 1 AND 80),
    starts_at      TIMESTAMPTZ NOT NULL,
    price_kes      NUMERIC(12, 2) NOT NULL CHECK (price_kes > 0),
    currency       TEXT NOT NULL DEFAULT 'KES' CHECK (currency = 'KES'),
    -- Legacy uniform-layout summary retained for compatibility; migration 002
    -- stores the authoritative per-row capacities in row_seat_counts.
    seat_rows      INTEGER NOT NULL CHECK (seat_rows BETWEEN 1 AND 26),
    seats_per_row  INTEGER NOT NULL CHECK (seats_per_row BETWEEN 1 AND 30),
    status         TEXT NOT NULL DEFAULT 'scheduled'
        CHECK (status IN ('scheduled', 'cancelled')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS showtimes_start_idx
    ON cinema.showtimes (starts_at, cinema_id);
CREATE INDEX IF NOT EXISTS showtimes_movie_idx
    ON cinema.showtimes (movie_id, starts_at);
CREATE INDEX IF NOT EXISTS showtimes_cinema_idx
    ON cinema.showtimes (cinema_id, starts_at);

CREATE TABLE IF NOT EXISTS cinema.bookings (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        TEXT NOT NULL,
    showtime_id    UUID NOT NULL REFERENCES cinema.showtimes(id) ON DELETE RESTRICT,
    status         TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'confirmed', 'cancelled', 'expired')),
    total_kes      NUMERIC(12, 2) NOT NULL CHECK (total_kes >= 0),
    currency       TEXT NOT NULL DEFAULT 'KES' CHECK (currency = 'KES'),
    guest_note     TEXT NOT NULL DEFAULT '',
    -- A pending row is a hold. Expired holds are released by the service
    -- reaper and are not counted as occupied by seat reads.
    expires_at     TIMESTAMPTZ NOT NULL,
    cancelled_at   TIMESTAMPTZ,
    cancel_reason  TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT bookings_id_showtime_unique UNIQUE (id, showtime_id)
);

CREATE INDEX IF NOT EXISTS bookings_user_idx
    ON cinema.bookings (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS bookings_showtime_idx
    ON cinema.bookings (showtime_id, status, expires_at);
CREATE INDEX IF NOT EXISTS bookings_pending_expiry_idx
    ON cinema.bookings (expires_at)
    WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS cinema.booking_seats (
    booking_id   UUID NOT NULL,
    showtime_id  UUID NOT NULL,
    seat_code    TEXT NOT NULL CHECK (seat_code ~ '^[A-Z]([1-9]|[12][0-9]|30)$'),
    price_kes    NUMERIC(12, 2) NOT NULL CHECK (price_kes >= 0),
    released_at  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (booking_id, seat_code),
    CONSTRAINT booking_seats_booking_showtime_fk
        FOREIGN KEY (booking_id, showtime_id)
        REFERENCES cinema.bookings (id, showtime_id) ON DELETE CASCADE
);

-- At most one live claim on a showtime seat. Released rows stay for audit and
-- do not block a later booking; the service locks the showtime while it
-- releases expired holds and inserts the new claim.
CREATE UNIQUE INDEX IF NOT EXISTS booking_seats_active_unique
    ON cinema.booking_seats (showtime_id, seat_code)
    WHERE released_at IS NULL;
CREATE INDEX IF NOT EXISTS booking_seats_showtime_idx
    ON cinema.booking_seats (showtime_id, released_at);

COMMENT ON SCHEMA cinema IS 'Cinema service-owned schema.';
COMMENT ON TABLE cinema.movies IS 'Film catalogue. Only public catalogue fields are exposed.';
COMMENT ON TABLE cinema.cinemas IS 'Physical cinema venues with map coordinates.';
COMMENT ON TABLE cinema.showtimes IS 'A scheduled screening and its seat layout/price.';
COMMENT ON TABLE cinema.bookings IS 'Seat holds/bookings. Pending rows expire without payment; confirmed rows are reserved for a payment integration.';
COMMENT ON TABLE cinema.booking_seats IS 'Seat claims. released_at is set on cancellation/expiry so the seat can be rebooked.';
COMMENT ON COLUMN cinema.bookings.expires_at IS 'End of the unpaid hold. The service reaper expires the row and releases its seats.';
