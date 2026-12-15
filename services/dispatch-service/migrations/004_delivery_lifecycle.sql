-- Courier delivery records and their lifecycle invariants.
--
-- A delivery had no record of its own. `RequestDelivery` flipped the vendor
-- sub-orders of a checkout to `orders.status = 'requested'` and that was the
-- whole of the service's knowledge: the driver feed, the accept step and
-- everything after it lived in the monolith (`GET /delivery/requests`,
-- `POST /delivery/driver/accept`), which had no pickup or delivered transition
-- at all. Nothing stored which courier took a parcel, which vehicle class
-- carried it, how heavy it was, or when it moved.
--
-- A checkout group is one parent order with one sub-order per vendor
-- (`orders.parent_order_id`), because the platform's food, grocery and liquor
-- verticals are vendor-sourced: each verified business ships its own basket.
-- The unit of courier work is therefore the *sub-order*, and there is one
-- delivery row per sub-order.
--
-- dispatch-service owns this table outright (see infra/db/OWNERSHIP.md). It
-- also mirrors `orders.status` in the same transaction, so the customer's order
-- view keeps working while the courier lifecycle lives here.
--
--   requested -> assigned -> picked_up -> delivered
--   requested | assigned -> cancelled
--
-- Idempotent: safe to re-apply.

CREATE TABLE IF NOT EXISTS deliveries (
    id                TEXT NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    -- The vendor sub-order this delivery fulfils.
    order_id          TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    -- The checkout group, so the customer can list one group's deliveries.
    parent_order_id   TEXT REFERENCES orders (id) ON DELETE CASCADE,
    customer_id       TEXT NOT NULL,
    merchant_id       TEXT,
    merchant_name     TEXT NOT NULL DEFAULT '',
    -- drivers.id, never a user id: the reservation index below depends on it.
    driver_id         TEXT REFERENCES drivers (id) ON DELETE SET NULL,
    status            TEXT NOT NULL DEFAULT 'requested',
    -- Which delivery vertical the sub-order came from.
    service           TEXT NOT NULL,
    -- The tier dispatch matched the load to, and the load itself.
    vehicle_type_id   TEXT REFERENCES vehicle_types (id) ON DELETE SET NULL,
    cargo_capacity_kg NUMERIC(10, 2) NOT NULL DEFAULT 0,
    cargo_weight_kg   NUMERIC(10, 2) NOT NULL DEFAULT 0,
    total_amount      NUMERIC(10, 2) NOT NULL DEFAULT 0,
    currency          TEXT NOT NULL DEFAULT 'Ksh',
    pickup_location   geography(Point, 4326) NOT NULL,
    dropoff_location  geography(Point, 4326),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    accepted_at       TIMESTAMPTZ,
    picked_up_at      TIMESTAMPTZ,
    delivered_at      TIMESTAMPTZ,
    cancelled_at      TIMESTAMPTZ,
    CONSTRAINT deliveries_status_check
        CHECK (status IN ('requested', 'assigned', 'picked_up', 'delivered', 'cancelled')),
    CONSTRAINT deliveries_service_check
        CHECK (service IN ('food', 'grocery', 'liquor'))
);

-- One live delivery per sub-order. A cancelled row is kept as the record of a
-- withdrawal, so the uniqueness is partial: re-publishing a sub-order after a
-- cancellation creates a fresh delivery rather than reusing the dead one.
CREATE UNIQUE INDEX IF NOT EXISTS deliveries_order_idx
    ON deliveries (order_id)
    WHERE status <> 'cancelled';

-- At most one active delivery per courier. Like the ride reservation, this is a
-- database invariant rather than a check the service hopes to win: a race that
-- would double-book a courier fails as a unique violation, which
-- services/deliveries.go maps to ErrCourierBusy.
CREATE UNIQUE INDEX IF NOT EXISTS deliveries_active_driver_idx
    ON deliveries (driver_id)
    WHERE status IN ('assigned', 'picked_up') AND driver_id IS NOT NULL;

-- The driver request feed reads open deliveries, oldest first.
CREATE INDEX IF NOT EXISTS deliveries_open_requests_idx
    ON deliveries (created_at DESC)
    WHERE status = 'requested';

-- Driver history, and the customer's per-checkout-group listing.
CREATE INDEX IF NOT EXISTS deliveries_driver_idx
    ON deliveries (driver_id, delivered_at DESC);
CREATE INDEX IF NOT EXISTS deliveries_parent_order_idx
    ON deliveries (parent_order_id);
