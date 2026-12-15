-- Courier offers: an expiry clock and a record of who declined what.
--
-- A request had no deadline. An unclaimed delivery sat in the feed forever,
-- held the sub-order with the partial unique index, and could not be
-- re-published until the customer cancelled it. An accepted delivery could also
-- sit in `assigned` forever if the courier went quiet: nothing re-offered it.
--
-- This migration gives every delivery an `expires_at` and records declines, so
-- a request can age out of the feed, be refused on accept, be re-opened after a
-- stale accept, and stop being shown to a courier who already passed on it.
--
-- Idempotent: safe to re-apply.
--
--   expires_at       when an unaccepted request stops being offered
--   delivery_declines  one row per (delivery, courier) that passed on it
--
-- The reaper in services/deliveries.go (ExpireStale) reads these: expired
-- requests become `cancelled` (re-opening the sub-order), and accepts older than
-- the accept TTL go back to `requested` with the courier released.

ALTER TABLE deliveries
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

-- Backfill rows published before this migration, then make the clock mandatory
-- so a new request cannot be created without one.
UPDATE deliveries
SET expires_at = created_at + INTERVAL '15 minutes'
WHERE expires_at IS NULL;

ALTER TABLE deliveries
    ALTER COLUMN expires_at SET DEFAULT (CURRENT_TIMESTAMP + INTERVAL '15 minutes'),
    ALTER COLUMN expires_at SET NOT NULL;

-- The reaper scans only open requests, so the index stays small.
CREATE INDEX IF NOT EXISTS deliveries_expiry_idx
    ON deliveries (expires_at)
    WHERE status = 'requested';

CREATE TABLE IF NOT EXISTS delivery_declines (
    delivery_id    TEXT NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
    driver_user_id TEXT NOT NULL,
    -- Free-text reason from the courier app; empty when it was a plain pass.
    reason         TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (delivery_id, driver_user_id)
);

-- The feed asks "has this courier declined this delivery?", and decline
-- telemetry is read per courier, so both directions are covered.
CREATE INDEX IF NOT EXISTS delivery_declines_driver_idx
    ON delivery_declines (driver_user_id, created_at DESC);
