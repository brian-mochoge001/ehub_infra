-- Vehicle tiers: what a driver actually drives, and what a trip may be
-- matched to.
--
-- The table held only a name and a passenger count, so a rider's choice could
-- not be matched to anything. `EligibleDriverIDs` compared the caller's
-- "service_type" against vehicle_type_id / name and, when the string named no
-- known vehicle type -- which was always the case for the app's 'taxi' and
-- 'motorbike' -- fell through to matching every online driver. The rider's
-- choice was decorative.
--
-- This migration adds the taxonomy dispatch matches on and seeds it. It is
-- applied by the bootstrap as the table owner (infra/docker-compose.yml and
-- infra/db/push_to_neon.ps1), so the dispatch runtime role keeps SELECT only.
--
--   class    BIKE | CAR | PICKUP | LORRY   (the physical kind of vehicle)
--   services ride | delivery               (the work it can be booked for)
--   matching same class, and at least the requested passenger/cargo capacity

ALTER TABLE vehicle_types
    ADD COLUMN IF NOT EXISTS tier_key TEXT,
    ADD COLUMN IF NOT EXISTS vehicle_class TEXT NOT NULL DEFAULT 'CAR',
    ADD COLUMN IF NOT EXISTS cargo_capacity_kg NUMERIC(10, 2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS services TEXT[] NOT NULL DEFAULT ARRAY['ride']::text[],
    ADD COLUMN IF NOT EXISTS display_order INTEGER NOT NULL DEFAULT 0;

-- Rows that predate the taxonomy (the monolith's own seed, or a dev fixture)
-- get a key derived from their name so the unique index below can be applied.
UPDATE vehicle_types
SET tier_key = lower(replace(trim(name), ' ', '_')),
    display_order = 99
WHERE tier_key IS NULL OR tier_key = '';

ALTER TABLE vehicle_types ALTER COLUMN tier_key SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS vehicle_types_tier_key_idx ON vehicle_types (tier_key);

ALTER TABLE vehicle_types DROP CONSTRAINT IF EXISTS vehicle_types_class_check;
ALTER TABLE vehicle_types ADD CONSTRAINT vehicle_types_class_check
    CHECK (vehicle_class IN ('BIKE', 'CAR', 'PICKUP', 'LORRY'));

ALTER TABLE vehicle_types DROP CONSTRAINT IF EXISTS vehicle_types_services_check;
ALTER TABLE vehicle_types ADD CONSTRAINT vehicle_types_services_check
    CHECK (services <@ ARRAY['ride', 'delivery']::text[]);

-- The bookable tiers, cheapest first. Bikes serve rides and deliveries; cars
-- serve rides; pickups and lorries serve deliveries only. `passenger_capacity`
-- is what the tier guarantees, and matching requires the driver's tier to be
-- at least as capable as the one the rider asked for.
INSERT INTO vehicle_types
    (id, name, tier_key, passenger_capacity, vehicle_class, cargo_capacity_kg, services, display_order, currency)
VALUES
    ('vt-ev-bike',   'EV Bike',   'ev_bike',   1, 'BIKE',     20, ARRAY['ride', 'delivery'], 1, 'Ksh'),
    ('vt-motorbike', 'Motorbike', 'motorbike', 1, 'BIKE',     20, ARRAY['ride', 'delivery'], 2, 'Ksh'),
    ('vt-economy',   'Economy',   'economy',   4, 'CAR',       0, ARRAY['ride'],            3, 'Ksh'),
    ('vt-normal',    'Normal',    'normal',    4, 'CAR',       0, ARRAY['ride'],            4, 'Ksh'),
    ('vt-xl',        'XL',        'xl',        6, 'CAR',       0, ARRAY['ride'],            5, 'Ksh'),
    ('vt-luxury',    'Luxury',    'luxury',    4, 'CAR',       0, ARRAY['ride'],            6, 'Ksh'),
    ('vt-pickup',    'Pickup',    'pickup',    3, 'PICKUP', 1000, ARRAY['delivery'],        7, 'Ksh'),
    ('vt-lorry',     'Lorry',     'lorry',     3, 'LORRY',  5000, ARRAY['delivery'],        8, 'Ksh')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    tier_key = EXCLUDED.tier_key,
    passenger_capacity = EXCLUDED.passenger_capacity,
    vehicle_class = EXCLUDED.vehicle_class,
    cargo_capacity_kg = EXCLUDED.cargo_capacity_kg,
    services = EXCLUDED.services,
    display_order = EXCLUDED.display_order,
    updated_at = CURRENT_TIMESTAMP;

-- The trip records what the rider asked for, so the driver request feed shows it
-- only to drivers who can serve it. Nullable: trips created before this
-- migration carry no requirement and stay visible to every driver.
ALTER TABLE taxi_trips
    ADD COLUMN IF NOT EXISTS vehicle_type_id TEXT REFERENCES vehicle_types(id) ON DELETE SET NULL;
