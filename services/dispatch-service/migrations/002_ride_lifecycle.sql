-- Ride lifecycle invariants for taxi_trips.
--
-- The ride flow is requested -> accepted -> in_transit -> completed, with
-- requested/accepted -> cancelled. Until now nothing enforced the two rules
-- that make that flow safe:
--
--   1. a driver may hold only one active ride at a time;
--   2. a rider may hold only one open ride at a time.
--
-- Both are now database-level invariants rather than checks the application
-- hopes to win. A race that used to double-book a driver now fails cleanly with
-- a unique violation, which services/rides.go maps to ErrDriverBusy /
-- ErrRiderBusy.
--
-- Idempotent: safe to re-apply.

-- 1. Normalise legacy data before the constraint exists.
--
-- eHubGo's AcceptRideRequest stored the driver's *user* id in taxi_trips.driver_id,
-- a column that references drivers(id). Readers work around it with
-- `d.id = t.driver_id OR d.user_id = t.driver_id`. Rewriting it to drivers.id
-- makes the column mean one thing, so the unique index below is a real
-- guarantee rather than one that can be side-stepped by writing the other id.
-- If this update is a no-op, the data was already normalised.
UPDATE taxi_trips t
SET driver_id = d.id
FROM drivers d
WHERE t.driver_id = d.user_id
  AND t.driver_id IS DISTINCT FROM d.id;

-- 2. At most one active ride per driver. drivers.id is the stored value, and
--    the index is what actually prevents a driver being reserved twice.
CREATE UNIQUE INDEX IF NOT EXISTS taxi_trips_active_driver_idx
    ON taxi_trips (driver_id)
    WHERE status IN ('accepted', 'in_transit') AND driver_id IS NOT NULL;

-- 3. At most one open ride per rider. Counting 'requested' as well as the
--    accepted states means a rider cannot stack ride requests while one is
--    still waiting for a driver.
CREATE UNIQUE INDEX IF NOT EXISTS taxi_trips_active_rider_idx
    ON taxi_trips (user_id)
    WHERE status IN ('requested', 'accepted', 'in_transit');

-- 4. The driver request feed reads open requests ordered by age.
CREATE INDEX IF NOT EXISTS taxi_trips_open_requests_idx
    ON taxi_trips (created_at DESC)
    WHERE status = 'requested';
