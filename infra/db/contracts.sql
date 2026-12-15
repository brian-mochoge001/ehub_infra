-- ============================================================================
-- Ownership contracts
-- ----------------------------------------------------------------------------
-- Declares, per extracted service, exactly which tables it may read and write,
-- and enforces that declaration with PostgreSQL table privileges. A service
-- that touches a table outside its contract gets `permission denied`, not
-- silent success. The human-readable matrix, the rationale and the procedure
-- for changing a contract live in infra/db/OWNERSHIP.md.
--
-- This file is idempotent and safe to re-run. It is applied automatically on a
-- fresh database (mounted into docker-entrypoint-initdb.d as 16_contracts.sql)
-- and can be applied to an existing database with:
--
--   docker cp infra/db/contracts.sql ehub_postgres:/tmp/contracts.sql
--   docker exec ehub_postgres psql -U user -d ehub_db -v ON_ERROR_STOP=1 -f /tmp/contracts.sql
--
-- Verify the result with infra/db/verify_contracts.sql.
--
-- DEV CREDENTIALS: the passwords below are local development defaults, not
-- secrets. Replace them (or supply them through your secret manager) before any
-- non-local deployment. Each service must connect with its own role - see the
-- DATABASE_URL values in infra/docker-compose.yml.
-- ============================================================================

-- ----------------------------------------------------------------------------
-- 1. Service roles
-- ----------------------------------------------------------------------------
-- Every role is a plain login: NOSUPERUSER, NOCREATEDB, NOCREATEROLE. It gets
-- no privileges by accident, only the table grants issued in step 4.
--
-- BYPASSRLS is granted deliberately and is a known deviation: the monolith's
-- row-level security policies filter on session context (get_app_user_id() /
-- has_role()) that the extracted services do not set, so enforcing RLS today
-- would silently hide rows from them. Table-level ownership (this file) is
-- enforced regardless. Dropping BYPASSRLS is tracked as follow-up work in
-- OWNERSHIP.md.
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT * FROM (VALUES
            ('ehub_auth',        'ehub-dev-auth'),
            ('ehub_wallet',      'ehub-dev-wallet'),
            ('ehub_dispatch',    'ehub-dev-dispatch'),
            ('ehub_fulfillment', 'ehub-dev-fulfillment'),
            ('ehub_b2b',         'ehub-dev-b2b'),
            ('ehub_c2c',         'ehub-dev-c2c'),
            ('ehub_estay',       'ehub-dev-estay'),
            ('ehub_merchant',    'ehub-dev-merchant'),
            ('ehub_cinema',      'ehub-dev-cinema'),
            ('ehub_travel',       'ehub-dev-travel'),
            ('ehub_food',         'ehub-dev-food'),
            ('ehub_grocery',      'ehub-dev-grocery'),
            ('ehub_identity',    'ehub-dev-identity'),
            ('ehub_liquor',      'ehub-dev-liquor')
        ) AS t(role_name, role_password)
    LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r.role_name) THEN
            EXECUTE format('CREATE ROLE %I LOGIN PASSWORD %L', r.role_name, r.role_password);
        END IF;
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT BYPASSRLS',
            r.role_name, r.role_password
        );
    END LOOP;
END;
$$;

-- ----------------------------------------------------------------------------
-- 2. Search paths
-- ----------------------------------------------------------------------------
-- The services issue unqualified table names. A role-level search_path keeps
-- the queries unchanged while resolving each name inside the schema the
-- service is allowed to see. Wallet, estay and cinema own dedicated schemas;
-- the rest of the tables are still co-located with the monolith in public (see
-- OWNERSHIP.md for why they cannot be moved yet).
ALTER ROLE ehub_auth        SET search_path = public;
ALTER ROLE ehub_wallet      SET search_path = wallet, public;
ALTER ROLE ehub_dispatch    SET search_path = public;
ALTER ROLE ehub_fulfillment SET search_path = public;
ALTER ROLE ehub_b2b         SET search_path = public;
ALTER ROLE ehub_c2c         SET search_path = public;
ALTER ROLE ehub_estay       SET search_path = estay;
ALTER ROLE ehub_merchant    SET search_path = public;
ALTER ROLE ehub_cinema      SET search_path = cinema;
ALTER ROLE ehub_travel      SET search_path = travel;
ALTER ROLE ehub_food        SET search_path = food;
ALTER ROLE ehub_grocery     SET search_path = grocery;
ALTER ROLE ehub_identity    SET search_path = identity;
ALTER ROLE ehub_liquor      SET search_path = liquor;

-- ----------------------------------------------------------------------------
-- 3. wallet-service schema
-- ----------------------------------------------------------------------------
-- wallet_* is the only table set with no writer outside wallet-service (the
-- monolith never references it), so it is the one domain that can be moved
-- behind a schema boundary today. The tables are created by
-- wallet-service/migrations/001_wallet.sql; the ALTER below relocates them on
-- databases that were initialised before that migration targeted the schema.
CREATE SCHEMA IF NOT EXISTS wallet;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'wallet_accounts',
        'wallet_transactions',
        'wallet_ledger_entries',
        'wallet_journal_lines',
        'wallet_provider_events'
    ]
    LOOP
        IF to_regclass('public.' || t) IS NOT NULL AND to_regclass('wallet.' || t) IS NULL THEN
            EXECUTE format('ALTER TABLE public.%I SET SCHEMA wallet', t);
        END IF;
    END LOOP;
END;
$$;

-- ----------------------------------------------------------------------------
-- 4. Grants - the contract itself
-- ----------------------------------------------------------------------------
GRANT USAGE ON SCHEMA public TO ehub_auth, ehub_dispatch, ehub_fulfillment, ehub_b2b, ehub_c2c, ehub_merchant;
GRANT USAGE ON SCHEMA wallet TO ehub_wallet;
GRANT USAGE ON SCHEMA estay TO ehub_estay;
GRANT USAGE ON SCHEMA cinema TO ehub_cinema;
CREATE SCHEMA IF NOT EXISTS travel;
GRANT USAGE ON SCHEMA travel TO ehub_travel;
CREATE SCHEMA IF NOT EXISTS food;
GRANT USAGE ON SCHEMA food TO ehub_food;
CREATE SCHEMA IF NOT EXISTS grocery;
GRANT USAGE ON SCHEMA grocery TO ehub_grocery;
GRANT USAGE ON SCHEMA identity TO ehub_identity;
GRANT USAGE ON SCHEMA liquor TO ehub_liquor;

-- auth-service owns identity: it is the only extracted writer of users and
-- user_roles (the monolith still writes them too; see OWNERSHIP.md).
GRANT SELECT, INSERT, UPDATE ON public.users TO ehub_auth;
GRANT SELECT, INSERT, DELETE ON public.user_roles TO ehub_auth;

-- wallet-service owns the ledger outright.
GRANT SELECT, INSERT, UPDATE ON
    wallet.wallet_accounts,
    wallet.wallet_transactions,
    wallet.wallet_ledger_entries,
    wallet.wallet_journal_lines,
    wallet.wallet_provider_events
TO ehub_wallet;

-- estay-service owns accommodation outright: host profiles, listings, photos,
-- amenities, calendars and wallet-backed bookings live in the `estay` schema,
-- and no other service (including the monolith) reads or writes them.
-- Amenities are seeded reference data, so the runtime role only reads that table.
GRANT SELECT ON estay.amenities TO ehub_estay;
GRANT SELECT, INSERT, UPDATE ON
    estay.hosts,
    estay.listings,
    estay.bookings
TO ehub_estay;
GRANT SELECT, INSERT, UPDATE, DELETE ON estay.listing_photos TO ehub_estay;
GRANT SELECT, INSERT, DELETE ON
    estay.listing_amenities,
    estay.calendar_blocks
TO ehub_estay;

-- cinema-service owns the film catalogue, venues, showtimes, wallet-paid
-- bookings and their seat claims outright. Cancellation/expiry releases a seat
-- by setting released_at, so the runtime role needs UPDATE but never DELETE.
GRANT SELECT, INSERT, UPDATE ON
    cinema.movies,
    cinema.cinemas,
    cinema.showtimes,
    cinema.bookings,
    cinema.booking_seats
TO ehub_cinema;

-- travel-service owns fixed schedules, provider seat configurations and
-- wallet-paid bookings. Seat claims are released by cancellation/expiry rather
-- than deleted, so the runtime role needs no DELETE privilege.
GRANT SELECT, INSERT, UPDATE ON
    travel.trips,
    travel.trip_seats,
    travel.bookings,
    travel.booking_seats
TO ehub_travel;

-- Food and grocery services own their catalogue and order rows. Admin setup
-- writes catalogue records; checkout services mutate their order lifecycle and
-- stock while public discovery reads active records.
GRANT SELECT, INSERT, UPDATE ON
    food.restaurants,
    food.menu_items,
    food.orders,
    food.order_items
TO ehub_food;
GRANT SELECT, INSERT, UPDATE ON
    grocery.stores,
    grocery.products
TO ehub_grocery;
GRANT SELECT, INSERT, UPDATE ON
    grocery.orders,
    grocery.order_items
TO ehub_grocery;

-- identity-service owns national-ID verification records and private evidence
-- metadata. DELETE is deliberately granted: the user can purge their identity
-- record, and account deletion cascades these rows. Raw ID numbers are never
-- stored; only a peppered hash and the last four digits survive an approval.
GRANT SELECT, INSERT, UPDATE, DELETE ON
    identity.verifications,
    identity.evidence
TO ehub_identity;
GRANT SELECT, INSERT, DELETE ON identity.verification_events TO ehub_identity;

-- liquor-service owns the eLiquor catalogue and unpaid checkout drafts. It
-- holds stock by decrementing products in the same transaction as an order and
-- releases it on cancellation/expiry, so UPDATE is required. There is no DELETE
-- grant: catalogue rows and order history are retained.
GRANT SELECT ON liquor.categories TO ehub_liquor;
GRANT SELECT, INSERT, UPDATE ON
    liquor.stores,
    liquor.products,
    liquor.orders,
    liquor.order_items
TO ehub_liquor;

-- merchant-service owns the vendor registry, miniservice enrolments,
-- verification evidence and store staff. The runtime path creates/updates
-- merchants, enrols capabilities, stores document references, records admin
-- document decisions, appends/reads the verification audit and maintains
-- owner-issued staff invitations. The service never hard-deletes staff; a
-- suspended row keeps the membership history.
GRANT SELECT, INSERT, UPDATE ON
    public.merchants,
    public.merchant_capabilities,
    public.merchant_documents,
    public.merchant_staff
TO ehub_merchant;
GRANT SELECT, INSERT ON public.merchant_verification_logs TO ehub_merchant;

-- dispatch-service reads the delivery/taxi domain and owns driver availability,
-- the two courier lifecycles, and the dispatch portion of an order's status.
-- It is a writer of taxi_trips and deliveries: each flow is only safe because
-- the partial unique indexes in its migration (002_ride_lifecycle.sql,
-- 004_delivery_lifecycle.sql) hold at the database, so these grants are what
-- make those lifecycles possible.
--
-- `deliveries` is dispatch's own table: no other role reads or writes it. It
-- mirrors `orders.status` for the courier steps, which is why dispatch also
-- holds UPDATE on orders (the monolith and fulfillment-service write the other
-- statuses; OWNERSHIP.md records the overlap).
--
-- `delivery_declines` is dispatch's too: one row per (delivery, courier) that
-- passed on an offer. It is insert-and-read only; rows disappear with the
-- delivery they belong to.
--
-- `ride_declines` mirrors that for ride offers: one row per (trip, driver) that
-- passed, insert-and-read only, rows disappear with the trip.
--
-- `delivery_proofs` is the courier's evidence (pickup/dropoff photos). Dispatch
-- writes and reads it outright; the photo itself lives in object storage, only
-- the URL is stored here.
--
-- `service_ratings` is dispatch's too: one row per author per finished ride or
-- delivery, holding the 1-5 score, a complaint/neutral/compliment and a note.
-- Dispatch writes and reads it outright, and refreshes `drivers.rating` (a
-- denormalized cache) in the same transaction.
--
-- `business_staff` is read only, and only to authorize a merchant member: the
-- owner and an active manager/cashier may stamp readiness, release an order and
-- reject a pickup photo. The merchant-service will own this table later; until
-- then dispatch reads it and never writes it.
GRANT SELECT ON
    public.addresses,
    public.businesses,
    public.business_staff,
    public.order_items,
    public.users,
    public.vehicle_types
TO ehub_dispatch;
GRANT SELECT, INSERT, UPDATE ON public.taxi_trips, public.deliveries TO ehub_dispatch;
GRANT SELECT, INSERT ON public.delivery_declines TO ehub_dispatch;
GRANT SELECT, INSERT ON public.ride_declines TO ehub_dispatch;
GRANT SELECT, INSERT, UPDATE ON public.delivery_proofs TO ehub_dispatch;
GRANT SELECT, INSERT, UPDATE ON public.service_ratings TO ehub_dispatch;
GRANT SELECT, UPDATE ON public.drivers TO ehub_dispatch;
GRANT SELECT, UPDATE ON public.orders TO ehub_dispatch;

-- fulfillment-service drives order status transitions.
GRANT SELECT, UPDATE ON public.orders TO ehub_fulfillment;

-- marketplace-b2b is a read-only view over the monolith's catalogue. It may
-- execute the SECURITY DEFINER pricing refresh, which rewrites the effective
-- product price when a scheduled discount starts or ends; the runtime role
-- itself still has no table write privileges.
GRANT SELECT ON
    public.products,
    public.categories,
    public.brands,
    public.product_models,
    public.businesses
TO ehub_b2b;
REVOKE ALL ON FUNCTION public.catalog_refresh_product_pricing(TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.catalog_refresh_product_pricing(TEXT) TO ehub_b2b;

-- marketplace-c2c owns its seller/listing tables (the monolith still writes
-- them too; see OWNERSHIP.md).
GRANT SELECT, INSERT, UPDATE ON public.c2c_sellers, public.c2c_listings TO ehub_c2c;
