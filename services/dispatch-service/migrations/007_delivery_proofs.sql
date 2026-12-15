-- Proof-of-collection, cashier release, and customer confirmation.
--
-- The courier lifecycle had no evidence and no hand-over step. A courier could
-- mark `picked_up` and `delivered` with a single button, and nothing recorded
-- *what* left the merchant or *what* arrived at the customer. The merchant had
-- no say between "courier has the goods" and "goods are on the way", and the
-- customer had no way to confirm receipt, so a delivery could only be "delivered"
-- once, by the courier.
--
-- This migration adds the two extra states the hand-over needs, a proof table,
-- and the timestamps each actor stamps:
--
--   requested -> assigned
--        -> picked_up            courier collected; a pickup photo is required
--        -> out_for_delivery     the cashier verified that photo and released it
--        -> delivered            courier captured a dropoff photo (soft complete)
--        -> completed            the customer confirmed receipt
--   requested | assigned -> cancelled
--
-- `picked_up` is deliberately not "on the road": the goods are with the courier
-- but the merchant has not blessed the hand-over. Only a merchant member (the
-- owner, a manager, or the cashier who served the order) may move a delivery to
-- `out_for_delivery`, and only against a pickup proof they can see.
--
-- `delivered` is a *soft* completion: the courier's dropoff photo is the
-- evidence, but the customer is prompted to confirm. Confirmation moves the
-- delivery to `completed`; the order side keeps reading `delivered` either way,
-- because the monolith's order views treat that as the terminal state.
--
-- Idempotent: safe to re-apply.

-- --------------------------------------------------------------------------
-- 1. Lifecycle states
-- --------------------------------------------------------------------------
-- The original CHECK from 004 listed the five states; the hand-over adds two.
ALTER TABLE deliveries DROP CONSTRAINT IF EXISTS deliveries_status_check;
ALTER TABLE deliveries ADD CONSTRAINT deliveries_status_check
    CHECK (status IN (
        'requested', 'assigned', 'picked_up', 'out_for_delivery',
        'delivered', 'completed', 'cancelled'
    ));

-- A courier holding a parcel that a cashier has released is just as busy as one
-- who has only collected it, so the reservation index must cover the new state.
-- Without this a courier could pick up a second job while still carrying the
-- first one out for delivery.
DROP INDEX IF EXISTS deliveries_active_driver_idx;
CREATE UNIQUE INDEX IF NOT EXISTS deliveries_active_driver_idx
    ON deliveries (driver_id)
    WHERE status IN ('assigned', 'picked_up', 'out_for_delivery') AND driver_id IS NOT NULL;

-- --------------------------------------------------------------------------
-- 2. Hand-over timestamps and the releasing cashier
-- --------------------------------------------------------------------------
ALTER TABLE deliveries
    -- When the cashier verified the pickup photo and released the order.
    ADD COLUMN IF NOT EXISTS out_for_delivery_at TIMESTAMPTZ,
    -- When the courier captured the dropoff photo (soft completion).
    ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ,
    -- When the customer confirmed receipt. Distinct from completed_at so a
    -- future auto-confirmation sweep can tell a confirmation from a timeout.
    ADD COLUMN IF NOT EXISTS customer_confirmed_at TIMESTAMPTZ,
    -- The merchant member (user id) who released the order. Kept for the
    -- per-cashier sales attribution the merchant dashboard will read.
    ADD COLUMN IF NOT EXISTS released_by TEXT;

-- --------------------------------------------------------------------------
-- 3. Proofs
-- --------------------------------------------------------------------------
-- One row per photo the courier submits. A pickup photo can be retaken (a
-- rejection, or a bad angle) and a delivery may carry more than one attempt at
-- each step, so this is an append-only history rather than columns on
-- `deliveries`. Exactly one proof per (delivery, kind) is `pending` at a time:
-- submitting a new one supersedes the previous pending row, and a cashier
-- verifies or rejects the pending pickup proof.
CREATE TABLE IF NOT EXISTS delivery_proofs (
    id               TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    delivery_id      TEXT NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
    -- pickup | dropoff
    kind             TEXT NOT NULL,
    -- Where the client uploaded the image. The backend stores the reference,
    -- not the bytes: the app uploads to object storage and sends the URL.
    photo_url        TEXT NOT NULL,
    -- The courier's user id who took the photo.
    taken_by         TEXT NOT NULL,
    taken_at         TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- pending | verified | rejected
    status           TEXT NOT NULL DEFAULT 'pending',
    -- The merchant member who acted on a pickup proof.
    verified_by      TEXT,
    verified_at      TIMESTAMPTZ,
    rejection_reason TEXT NOT NULL DEFAULT '',
    -- Free-text from the courier (e.g. "left at the gate").
    notes            TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT delivery_proofs_kind_check
        CHECK (kind IN ('pickup', 'dropoff')),
    CONSTRAINT delivery_proofs_status_check
        CHECK (status IN ('pending', 'verified', 'rejected'))
);

-- The cashier's queue and the customer's tracking read the latest proof of each
-- kind, so the index serves that lookup directly.
CREATE INDEX IF NOT EXISTS delivery_proofs_delivery_idx
    ON delivery_proofs (delivery_id, kind, created_at DESC);

-- --------------------------------------------------------------------------
-- 4. Contracts
-- --------------------------------------------------------------------------
-- `delivery_proofs` is dispatch's own table, like `delivery_declines`: no other
-- role reads or writes it. The grants live in contracts.sql so the verifier
-- keeps them honest; this migration is schema only.
