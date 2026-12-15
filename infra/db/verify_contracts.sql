-- ============================================================================
-- Ownership contract verification
-- ----------------------------------------------------------------------------
-- Asserts that the privileges actually held by each service role match the
-- contract declared in infra/db/contracts.sql - both directions:
--
--   MISSING  a privilege the contract promises but the role does not hold
--   EXTRA    a privilege the role holds but the contract does not declare
--
-- Run after applying contracts.sql (or whenever a grant is suspected to have
-- drifted). Exits non-zero on any violation:
--
--   docker exec -i ehub_postgres psql -U user -d ehub_db -v ON_ERROR_STOP=1 `
--     -f - < infra/db/verify_contracts.sql                          # PowerShell
-- ============================================================================

DROP TABLE IF EXISTS _contract_expected;
CREATE TEMP TABLE _contract_expected (role_name text, rel text, priv text);

INSERT INTO _contract_expected VALUES
    -- auth-service
    ('ehub_auth',        'public.users',                     'SELECT'),
    ('ehub_auth',        'public.users',                     'INSERT'),
    ('ehub_auth',        'public.users',                     'UPDATE'),
    ('ehub_auth',        'public.user_roles',                'SELECT'),
    ('ehub_auth',        'public.user_roles',                'INSERT'),
    ('ehub_auth',        'public.user_roles',                'DELETE'),
    -- wallet-service
    ('ehub_wallet',      'wallet.wallet_accounts',           'SELECT'),
    ('ehub_wallet',      'wallet.wallet_accounts',           'INSERT'),
    ('ehub_wallet',      'wallet.wallet_accounts',           'UPDATE'),
    ('ehub_wallet',      'wallet.wallet_transactions',       'SELECT'),
    ('ehub_wallet',      'wallet.wallet_transactions',       'INSERT'),
    ('ehub_wallet',      'wallet.wallet_transactions',       'UPDATE'),
    ('ehub_wallet',      'wallet.wallet_ledger_entries',     'SELECT'),
    ('ehub_wallet',      'wallet.wallet_ledger_entries',     'INSERT'),
    ('ehub_wallet',      'wallet.wallet_ledger_entries',     'UPDATE'),
    ('ehub_wallet',      'wallet.wallet_journal_lines',      'SELECT'),
    ('ehub_wallet',      'wallet.wallet_journal_lines',      'INSERT'),
    ('ehub_wallet',      'wallet.wallet_journal_lines',      'UPDATE'),
    ('ehub_wallet',      'wallet.wallet_provider_events',    'SELECT'),
    ('ehub_wallet',      'wallet.wallet_provider_events',    'INSERT'),
    ('ehub_wallet',      'wallet.wallet_provider_events',    'UPDATE'),
    -- estay-service
    ('ehub_estay',       'estay.amenities',                  'SELECT'),
    ('ehub_estay',       'estay.hosts',                      'SELECT'),
    ('ehub_estay',       'estay.hosts',                      'INSERT'),
    ('ehub_estay',       'estay.hosts',                      'UPDATE'),
    ('ehub_estay',       'estay.listings',                   'SELECT'),
    ('ehub_estay',       'estay.listings',                   'INSERT'),
    ('ehub_estay',       'estay.listings',                   'UPDATE'),
    ('ehub_estay',       'estay.bookings',                   'SELECT'),
    ('ehub_estay',       'estay.bookings',                   'INSERT'),
    ('ehub_estay',       'estay.bookings',                   'UPDATE'),
    ('ehub_estay',       'estay.listing_photos',             'SELECT'),
    ('ehub_estay',       'estay.listing_photos',             'INSERT'),
    ('ehub_estay',       'estay.listing_photos',             'UPDATE'),
    ('ehub_estay',       'estay.listing_photos',             'DELETE'),
    ('ehub_estay',       'estay.listing_amenities',          'SELECT'),
    ('ehub_estay',       'estay.listing_amenities',          'INSERT'),
    ('ehub_estay',       'estay.listing_amenities',          'DELETE'),
    ('ehub_estay',       'estay.calendar_blocks',            'SELECT'),
    ('ehub_estay',       'estay.calendar_blocks',            'INSERT'),
    ('ehub_estay',       'estay.calendar_blocks',            'DELETE'),
    -- cinema-service
    ('ehub_cinema',      'cinema.movies',                    'SELECT'),
    ('ehub_cinema',      'cinema.movies',                    'INSERT'),
    ('ehub_cinema',      'cinema.movies',                    'UPDATE'),
    ('ehub_cinema',      'cinema.cinemas',                   'SELECT'),
    ('ehub_cinema',      'cinema.cinemas',                   'INSERT'),
    ('ehub_cinema',      'cinema.cinemas',                   'UPDATE'),
    ('ehub_cinema',      'cinema.showtimes',                 'SELECT'),
    ('ehub_cinema',      'cinema.showtimes',                 'INSERT'),
    ('ehub_cinema',      'cinema.showtimes',                 'UPDATE'),
    ('ehub_cinema',      'cinema.bookings',                  'SELECT'),
    ('ehub_cinema',      'cinema.bookings',                  'INSERT'),
    ('ehub_cinema',      'cinema.bookings',                  'UPDATE'),
    ('ehub_cinema',      'cinema.booking_seats',             'SELECT'),
    ('ehub_cinema',      'cinema.booking_seats',             'INSERT'),
    ('ehub_cinema',      'cinema.booking_seats',             'UPDATE'),
    -- travel-service
    ('ehub_travel',      'travel.trips',                     'SELECT'),
    ('ehub_travel',      'travel.trips',                     'INSERT'),
    ('ehub_travel',      'travel.trips',                     'UPDATE'),
    ('ehub_travel',      'travel.trip_seats',                'SELECT'),
    ('ehub_travel',      'travel.trip_seats',                'INSERT'),
    ('ehub_travel',      'travel.trip_seats',                'UPDATE'),
    ('ehub_travel',      'travel.bookings',                  'SELECT'),
    ('ehub_travel',      'travel.bookings',                  'INSERT'),
    ('ehub_travel',      'travel.bookings',                  'UPDATE'),
    ('ehub_travel',      'travel.booking_seats',              'SELECT'),
    ('ehub_travel',      'travel.booking_seats',              'INSERT'),
    ('ehub_travel',      'travel.booking_seats',              'UPDATE'),
    -- food-service
    ('ehub_food',        'food.restaurants',                  'SELECT'),
    ('ehub_food',        'food.restaurants',                  'INSERT'),
    ('ehub_food',        'food.restaurants',                  'UPDATE'),
    ('ehub_food',        'food.menu_items',                   'SELECT'),
    ('ehub_food',        'food.menu_items',                   'INSERT'),
    ('ehub_food',        'food.menu_items',                   'UPDATE'),
    ('ehub_food',        'food.orders',                       'SELECT'),
    ('ehub_food',        'food.orders',                       'INSERT'),
    ('ehub_food',        'food.orders',                       'UPDATE'),
    ('ehub_food',        'food.order_items',                  'SELECT'),
    ('ehub_food',        'food.order_items',                  'INSERT'),
    -- grocery-service
    ('ehub_grocery',     'grocery.stores',                    'SELECT'),
    ('ehub_grocery',     'grocery.stores',                    'INSERT'),
    ('ehub_grocery',     'grocery.stores',                    'UPDATE'),
    ('ehub_grocery',     'grocery.products',                  'SELECT'),
    ('ehub_grocery',     'grocery.products',                  'INSERT'),
    ('ehub_grocery',     'grocery.products',                  'UPDATE'),
    ('ehub_grocery',     'grocery.orders',                    'SELECT'),
    ('ehub_grocery',     'grocery.orders',                    'INSERT'),
    ('ehub_grocery',     'grocery.orders',                    'UPDATE'),
    ('ehub_grocery',     'grocery.order_items',               'SELECT'),
    ('ehub_grocery',     'grocery.order_items',               'INSERT'),
    ('ehub_grocery',     'grocery.order_items',               'UPDATE'),
    -- identity-service
    ('ehub_identity',    'identity.verifications',           'SELECT'),
    ('ehub_identity',    'identity.verifications',           'INSERT'),
    ('ehub_identity',    'identity.verifications',           'UPDATE'),
    ('ehub_identity',    'identity.verifications',           'DELETE'),
    ('ehub_identity',    'identity.evidence',                'SELECT'),
    ('ehub_identity',    'identity.evidence',                'INSERT'),
    ('ehub_identity',    'identity.evidence',                'UPDATE'),
    ('ehub_identity',    'identity.evidence',                'DELETE'),
    ('ehub_identity',    'identity.verification_events',     'SELECT'),
    ('ehub_identity',    'identity.verification_events',     'INSERT'),
    ('ehub_identity',    'identity.verification_events',     'DELETE'),
    -- liquor-service
    ('ehub_liquor',      'liquor.categories',                'SELECT'),
    ('ehub_liquor',      'liquor.stores',                    'SELECT'),
    ('ehub_liquor',      'liquor.stores',                    'INSERT'),
    ('ehub_liquor',      'liquor.stores',                    'UPDATE'),
    ('ehub_liquor',      'liquor.products',                  'SELECT'),
    ('ehub_liquor',      'liquor.products',                  'INSERT'),
    ('ehub_liquor',      'liquor.products',                  'UPDATE'),
    ('ehub_liquor',      'liquor.orders',                    'SELECT'),
    ('ehub_liquor',      'liquor.orders',                    'INSERT'),
    ('ehub_liquor',      'liquor.orders',                    'UPDATE'),
    ('ehub_liquor',      'liquor.order_items',               'SELECT'),
    ('ehub_liquor',      'liquor.order_items',               'INSERT'),
    ('ehub_liquor',      'liquor.order_items',               'UPDATE'),
    -- merchant-service
    ('ehub_merchant',    'public.merchants',                 'SELECT'),
    ('ehub_merchant',    'public.merchants',                 'INSERT'),
    ('ehub_merchant',    'public.merchants',                 'UPDATE'),
    ('ehub_merchant',    'public.merchant_capabilities',     'SELECT'),
    ('ehub_merchant',    'public.merchant_capabilities',     'INSERT'),
    ('ehub_merchant',    'public.merchant_capabilities',     'UPDATE'),
    ('ehub_merchant',    'public.merchant_documents',        'SELECT'),
    ('ehub_merchant',    'public.merchant_documents',        'INSERT'),
    ('ehub_merchant',    'public.merchant_documents',        'UPDATE'),
    ('ehub_merchant',    'public.merchant_staff',            'SELECT'),
    ('ehub_merchant',    'public.merchant_staff',            'INSERT'),
    ('ehub_merchant',    'public.merchant_staff',            'UPDATE'),
    ('ehub_merchant',    'public.merchant_verification_logs', 'SELECT'),
    ('ehub_merchant',    'public.merchant_verification_logs', 'INSERT'),
    -- dispatch-service
    ('ehub_dispatch',    'public.addresses',                 'SELECT'),
    ('ehub_dispatch',    'public.businesses',                'SELECT'),
    ('ehub_dispatch',    'public.business_staff',            'SELECT'),
    ('ehub_dispatch',    'public.deliveries',                'SELECT'),
    ('ehub_dispatch',    'public.deliveries',                'INSERT'),
    ('ehub_dispatch',    'public.deliveries',                'UPDATE'),
    ('ehub_dispatch',    'public.delivery_declines',         'SELECT'),
    ('ehub_dispatch',    'public.delivery_declines',         'INSERT'),
    ('ehub_dispatch',    'public.ride_declines',             'SELECT'),
    ('ehub_dispatch',    'public.ride_declines',             'INSERT'),
    ('ehub_dispatch',    'public.delivery_proofs',           'SELECT'),
    ('ehub_dispatch',    'public.delivery_proofs',           'INSERT'),
    ('ehub_dispatch',    'public.delivery_proofs',           'UPDATE'),
    ('ehub_dispatch',    'public.service_ratings',           'SELECT'),
    ('ehub_dispatch',    'public.service_ratings',           'INSERT'),
    ('ehub_dispatch',    'public.service_ratings',           'UPDATE'),
    ('ehub_dispatch',    'public.order_items',               'SELECT'),
    ('ehub_dispatch',    'public.taxi_trips',                'SELECT'),
    ('ehub_dispatch',    'public.taxi_trips',                'INSERT'),
    ('ehub_dispatch',    'public.taxi_trips',                'UPDATE'),
    ('ehub_dispatch',    'public.users',                     'SELECT'),
    ('ehub_dispatch',    'public.vehicle_types',             'SELECT'),
    ('ehub_dispatch',    'public.drivers',                   'SELECT'),
    ('ehub_dispatch',    'public.drivers',                   'UPDATE'),
    ('ehub_dispatch',    'public.orders',                    'SELECT'),
    ('ehub_dispatch',    'public.orders',                    'UPDATE'),
    -- fulfillment-service
    ('ehub_fulfillment', 'public.orders',                    'SELECT'),
    ('ehub_fulfillment', 'public.orders',                    'UPDATE'),
    -- marketplace-b2b
    ('ehub_b2b',         'public.products',                  'SELECT'),
    ('ehub_b2b',         'public.categories',                'SELECT'),
    ('ehub_b2b',         'public.brands',                    'SELECT'),
    ('ehub_b2b',         'public.product_models',            'SELECT'),
    ('ehub_b2b',         'public.businesses',                'SELECT'),
    -- marketplace-c2c
    ('ehub_c2c',         'public.c2c_sellers',               'SELECT'),
    ('ehub_c2c',         'public.c2c_sellers',               'INSERT'),
    ('ehub_c2c',         'public.c2c_sellers',               'UPDATE'),
    ('ehub_c2c',         'public.c2c_listings',              'SELECT'),
    ('ehub_c2c',         'public.c2c_listings',              'INSERT'),
    ('ehub_c2c',         'public.c2c_listings',              'UPDATE');

DO $$
DECLARE
    missing text[];
    extra   text[];
BEGIN
    SELECT array_agg(format('%s %s %s', e.role_name, e.priv, e.rel) ORDER BY e.role_name, e.rel, e.priv)
      INTO missing
      FROM _contract_expected e
     WHERE NOT has_table_privilege(e.role_name, e.rel, e.priv);

    WITH actual AS (
        SELECT r.rolname                          AS role_name,
               n.nspname || '.' || c.relname      AS rel,
               upper(a.privilege_type)            AS priv
          FROM pg_class c
          JOIN pg_namespace n ON n.oid = c.relnamespace
          CROSS JOIN LATERAL aclexplode(coalesce(c.relacl, acldefault('r', c.relowner))) a
          JOIN pg_roles r ON r.oid = a.grantee
         WHERE c.relkind = 'r'
           AND n.nspname IN ('public', 'wallet', 'estay', 'cinema', 'travel', 'food', 'grocery', 'identity', 'liquor')
           AND r.rolname LIKE 'ehub\_%'
    )
    SELECT array_agg(format('%s %s %s', a.role_name, a.priv, a.rel) ORDER BY a.role_name, a.rel, a.priv)
      INTO extra
      FROM actual a
     WHERE NOT EXISTS (
         SELECT 1 FROM _contract_expected e
          WHERE e.role_name = a.role_name AND e.rel = a.rel AND e.priv = a.priv
     );

    IF missing IS NOT NULL OR extra IS NOT NULL THEN
        RAISE EXCEPTION E'ownership contract violation\n  MISSING: %\n  EXTRA:   %',
            coalesce(array_to_string(missing, ', '), '-'),
            coalesce(array_to_string(extra, ', '), '-');
    END IF;

    IF NOT has_function_privilege(
        'ehub_b2b',
        'public.catalog_refresh_product_pricing(text)',
        'EXECUTE'
    ) THEN
        RAISE EXCEPTION 'ownership contract violation: ehub_b2b cannot execute catalog_refresh_product_pricing(text)';
    END IF;

    RAISE NOTICE 'ownership contracts verified';
END;
$$;

-- Effective contract, for human review.
SELECT role_name,
       rel,
       string_agg(priv, ', ' ORDER BY priv) AS privileges,
       bool_and(has_table_privilege(role_name, rel, priv)) AS enforced
  FROM _contract_expected
 GROUP BY role_name, rel
 ORDER BY role_name, rel;
