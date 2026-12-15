-- Ride hardening: offer expiry, decline telemetry, cancellation attribution,
-- the priced leg, and a trustworthy driver-presence timestamp.
--
-- Rides previously had no offer window: a request stayed bookable until someone
-- took it or the rider cancelled. A courier also had no way to pass on an offer,
-- so the feed showed the same job forever. Cancellation left no record of who
-- withdrew the ride or why. The ride fare was whatever the client sent.
--
-- This migration adds the storage those behaviours need. The lifecycle code in
-- services/rides.go owns them; nothing here changes an existing row's status.

ALTER TABLE taxi_trips
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS cancelled_by TEXT,
    ADD COLUMN IF NOT EXISTS cancel_reason TEXT,
    ADD COLUMN IF NOT EXISTS distance_km NUMERIC(10, 2),
    ADD COLUMN IF NOT EXISTS duration_minutes NUMERIC(10, 2);

-- Historical rows have already served their purpose; stamping them with a past
-- expiry keeps the new NOT NULL honest. Only `requested` rows are swept.
UPDATE taxi_trips
SET expires_at = COALESCE(created_at, CURRENT_TIMESTAMP) + INTERVAL '15 minutes'
WHERE expires_at IS NULL;

ALTER TABLE taxi_trips
    ALTER COLUMN expires_at SET DEFAULT (CURRENT_TIMESTAMP + INTERVAL '15 minutes');

ALTER TABLE taxi_trips
    ALTER COLUMN expires_at SET NOT NULL;

-- The reaper scans open requests and stale accepts; both indexes keep it from
-- walking the whole trip history.
CREATE INDEX IF NOT EXISTS taxi_trips_expires_idx
    ON taxi_trips (expires_at)
    WHERE status = 'requested';

CREATE INDEX IF NOT EXISTS taxi_trips_stale_accept_idx
    ON taxi_trips (accepted_at)
    WHERE status = 'accepted';

-- One row per (trip, driver) that passed on the offer. A declined offer never
-- reappears in that driver's feed. Rows disappear with the trip.
CREATE TABLE IF NOT EXISTS ride_declines (
    trip_id        TEXT NOT NULL REFERENCES taxi_trips(id) ON DELETE CASCADE,
    driver_user_id TEXT NOT NULL,
    reason         TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (trip_id, driver_user_id)
);

CREATE INDEX IF NOT EXISTS ride_declines_driver_idx
    ON ride_declines (driver_user_id, created_at DESC);

-- `drivers.updated_at` changes for status edits too, so it cannot answer "when
-- did this driver last report a position". The feeds use this column to stop
-- showing jobs to a driver whose durable location has gone stale.
ALTER TABLE drivers
    ADD COLUMN IF NOT EXISTS last_location_at TIMESTAMPTZ;

UPDATE drivers
SET last_location_at = updated_at
WHERE last_location_at IS NULL
  AND last_location IS NOT NULL;

COMMENT ON COLUMN taxi_trips.expires_at IS
    'When a requested trip stops being offered; the reaper cancels it after this point.';
COMMENT ON COLUMN taxi_trips.cancelled_by IS
    'User id that withdrew the trip, or system for an expired offer.';
COMMENT ON COLUMN ride_declines.driver_user_id IS
    'Driver user id, matching the dispatch.Trip contract.';
COMMENT ON COLUMN drivers.last_location_at IS
    'When last_location was last refreshed by the location endpoint.';
