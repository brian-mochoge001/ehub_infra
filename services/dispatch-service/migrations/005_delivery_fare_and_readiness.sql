-- Delivery pricing, the leg it was priced on, and the vendor hand-over gate.
--
-- A delivery stored the sub-order's own total but had no delivery *fee* of its
-- own: the fare lived only in the client. This migration gives the delivery a
-- server-computed fare (see services/pricing.go), the leg it was computed from
-- so the charge is reproducible, and the merchant's "ready for pickup" stamp.
--
-- Vendor readiness is a timestamp, not a status, on purpose. A merchant prepares
-- the basket while a courier is still being found, so readiness and assignment
-- are independent facts: `vendor_ready_at` may be stamped from either
-- `requested` or `assigned`, and it does not change the courier state machine.
-- `PickUp` requires it (services/deliveries.go), which is the contract the
-- merchant order app will plug into. Until that app ships, the merchant stamps
-- readiness through the same dispatch endpoint the app will call.
--
-- Idempotent: safe to re-apply.

ALTER TABLE deliveries
    ADD COLUMN IF NOT EXISTS fare_amount NUMERIC(10, 2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS fare_currency TEXT NOT NULL DEFAULT 'Ksh',
    -- The pickup -> dropoff leg the fare was computed from.
    ADD COLUMN IF NOT EXISTS distance_km NUMERIC(10, 3),
    ADD COLUMN IF NOT EXISTS duration_minutes NUMERIC(10, 2),
    -- When the merchant confirmed the basket is ready to collect.
    ADD COLUMN IF NOT EXISTS vendor_ready_at TIMESTAMPTZ;

-- The merchant's readiness endpoint looks a delivery up by id and checks the
-- caller owns the merchant, so it needs no new index beyond the primary key.
