-- ============================================================================
-- Optional local demo catalogue
-- ----------------------------------------------------------------------------
-- Creates a small in-house catalogue with a real deep category tree, brands,
-- models, a featured product, a normal scheduled discount and a flash sale.
-- This is for local verification only; do not run it against production.
--
-- Prerequisites: services/eHubGo/schema.sql and
-- services/marketplace-b2b/migrations/001_catalog_taxonomy_and_promotions.sql
-- have been applied. Run as the database owner (the B2B runtime role is
-- read-only). Intended for a fresh local database; if a real catalogue already
-- uses these names, load it into a separate local database instead.
--
--   docker cp infra/db/demo_catalog.sql ehub_postgres:/tmp/demo_catalog.sql
--   docker exec ehub_postgres psql -U user -d ehub_db -v ON_ERROR_STOP=1 \
--     -f /tmp/demo_catalog.sql
-- ============================================================================

BEGIN;

-- The catalogue needs a business owner. This demo user/business pair is
-- intentionally isolated from real accounts.
INSERT INTO users (id, email, password_hash, first_name, last_name)
VALUES (
    'demo-catalog-user',
    'demo.catalog@ehub.local',
    'demo-only-not-a-login',
    'Demo',
    'Catalogue'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO businesses (
    id, owner_id, name, description, miniservice_type, is_active,
    verification_status, rating, review_count
)
VALUES (
    'demo-catalog-business',
    'demo-catalog-user',
    'eHub Demo Store',
    'Local demo storefront for the in-house catalogue.',
    'grocery',
    TRUE,
    'approved',
    4.8,
    128
)
ON CONFLICT (id) DO NOTHING;

-- ----------------------------------------------------------------------------
-- Category tree: Electronics > Smartphones, Electronics > Laptops,
-- Fashion > Men > Shoes
-- ----------------------------------------------------------------------------
INSERT INTO categories (id, name, description, parent_id, sort_order)
VALUES
    ('demo-electronics', 'Electronics', 'Phones, laptops and accessories', NULL, 10),
    ('demo-smartphones', 'Smartphones', 'Phones by brand and model', 'demo-electronics', 10),
    ('demo-laptops', 'Laptops', 'Portable computers', 'demo-electronics', 20),
    ('demo-fashion', 'Fashion', 'Clothing and footwear', NULL, 20),
    ('demo-men', 'Men', 'Menswear', 'demo-fashion', 10),
    ('demo-shoes', 'Shoes', 'Sneakers and formal shoes', 'demo-men', 10)
ON CONFLICT (id) DO NOTHING;

-- ----------------------------------------------------------------------------
-- Brands and models
-- ----------------------------------------------------------------------------
INSERT INTO brands (id, name, logo_url, category_id)
VALUES
    ('demo-brand-samsung', 'Samsung', 'https://placehold.co/160x160/0f172a/ffffff?text=S', 'demo-smartphones'),
    ('demo-brand-apple', 'Apple', 'https://placehold.co/160x160/111827/ffffff?text=A', 'demo-smartphones'),
    ('demo-brand-lenovo', 'Lenovo', 'https://placehold.co/160x160/991b1b/ffffff?text=L', 'demo-laptops'),
    ('demo-brand-nike', 'Nike', 'https://placehold.co/160x160/111827/ffffff?text=N', 'demo-shoes')
ON CONFLICT (id) DO NOTHING;

INSERT INTO product_models (id, brand_id, name, image_url)
VALUES
    ('demo-model-galaxy-s24', 'demo-brand-samsung', 'Galaxy S24', 'https://placehold.co/400x400/e5e7eb/111827?text=Galaxy+S24'),
    ('demo-model-iphone-15', 'demo-brand-apple', 'iPhone 15', 'https://placehold.co/400x400/e5e7eb/111827?text=iPhone+15'),
    ('demo-model-thinkpad-x1', 'demo-brand-lenovo', 'ThinkPad X1 Carbon', 'https://placehold.co/400x400/e5e7eb/111827?text=ThinkPad+X1'),
    ('demo-model-air-max-270', 'demo-brand-nike', 'Air Max 270', 'https://placehold.co/400x400/e5e7eb/111827?text=Air+Max+270')
ON CONFLICT (id) DO NOTHING;

-- ----------------------------------------------------------------------------
-- Products. Prices are KES. The insert trigger stores the list price in
-- original_price; the discount trigger then applies the effective price.
-- ----------------------------------------------------------------------------
INSERT INTO products (
    id, business_id, name, description, price, currency, stock_quantity,
    category_id, brand_id, model_id, image_urls, rating, review_count,
    is_featured, is_flash_sale, discount_percentage
)
VALUES
    (
        'demo-product-galaxy-s24',
        'demo-catalog-business',
        'Samsung Galaxy S24',
        'Flagship Android phone with a 6.2" display, 256 GB storage and Galaxy AI.',
        119999.00,
        'KES',
        25,
        'demo-smartphones',
        'demo-brand-samsung',
        'demo-model-galaxy-s24',
        ARRAY['https://placehold.co/800x800/e5e7eb/111827?text=Galaxy+S24'],
        4.8,
        312,
        TRUE,
        FALSE,
        0
    ),
    (
        'demo-product-iphone-15',
        'demo-catalog-business',
        'Apple iPhone 15',
        '128 GB iPhone 15 with Dynamic Island and USB-C.',
        139999.00,
        'KES',
        18,
        'demo-smartphones',
        'demo-brand-apple',
        'demo-model-iphone-15',
        ARRAY['https://placehold.co/800x800/e5e7eb/111827?text=iPhone+15'],
        4.9,
        428,
        TRUE,
        FALSE,
        0
    ),
    (
        'demo-product-thinkpad-x1',
        'demo-catalog-business',
        'Lenovo ThinkPad X1 Carbon',
        '14" business laptop, Intel Core Ultra 7, 32 GB RAM and 1 TB SSD.',
        189999.00,
        'KES',
        10,
        'demo-laptops',
        'demo-brand-lenovo',
        'demo-model-thinkpad-x1',
        ARRAY['https://placehold.co/800x800/e5e7eb/111827?text=ThinkPad+X1'],
        4.7,
        96,
        TRUE,
        FALSE,
        0
    ),
    (
        'demo-product-air-max-270',
        'demo-catalog-business',
        'Nike Air Max 270',
        'Everyday sneaker with a large Air unit and breathable mesh upper.',
        15999.00,
        'KES',
        40,
        'demo-shoes',
        'demo-brand-nike',
        'demo-model-air-max-270',
        ARRAY['https://placehold.co/800x800/e5e7eb/111827?text=Air+Max+270'],
        4.6,
        214,
        FALSE,
        FALSE,
        0
    )
ON CONFLICT (id) DO NOTHING;

-- A flash sale that is live now and ends in two days.
INSERT INTO product_discounts (
    product_id, discount_type, discount_value, start_at, end_at,
    is_flash_sale, label
)
SELECT
    'demo-product-galaxy-s24', 'percentage', 15,
    now() - INTERVAL '1 hour', now() + INTERVAL '2 days',
    TRUE, 'Demo flash sale'
WHERE NOT EXISTS (
    SELECT 1 FROM product_discounts
    WHERE product_id = 'demo-product-galaxy-s24'
      AND label = 'Demo flash sale'
);

-- A normal (non-flash) scheduled discount that runs for a week.
INSERT INTO product_discounts (
    product_id, discount_type, discount_value, start_at, end_at,
    is_flash_sale, label
)
SELECT
    'demo-product-iphone-15', 'percentage', 10,
    now() - INTERVAL '1 day', now() + INTERVAL '7 days',
    FALSE, 'Demo weekly deal'
WHERE NOT EXISTS (
    SELECT 1 FROM product_discounts
    WHERE product_id = 'demo-product-iphone-15'
      AND label = 'Demo weekly deal'
);

-- A second live flash sale in Fashion > Men > Shoes.
INSERT INTO product_discounts (
    product_id, discount_type, discount_value, start_at, end_at,
    is_flash_sale, label
)
SELECT
    'demo-product-air-max-270', 'percentage', 20,
    now() - INTERVAL '30 minutes', now() + INTERVAL '1 day',
    TRUE, 'Demo shoe flash sale'
WHERE NOT EXISTS (
    SELECT 1 FROM product_discounts
    WHERE product_id = 'demo-product-air-max-270'
      AND label = 'Demo shoe flash sale'
);

-- Keep the seed re-runnable: re-loading it restores the demo windows after the
-- verification step deliberately expires a sale.
UPDATE product_discounts
SET discount_type = 'percentage',
    discount_value = 15,
    start_at = now() - INTERVAL '1 hour',
    end_at = now() + INTERVAL '2 days',
    is_flash_sale = TRUE,
    updated_at = now()
WHERE product_id = 'demo-product-galaxy-s24'
  AND label = 'Demo flash sale';

UPDATE product_discounts
SET discount_type = 'percentage',
    discount_value = 10,
    start_at = now() - INTERVAL '1 day',
    end_at = now() + INTERVAL '7 days',
    is_flash_sale = FALSE,
    updated_at = now()
WHERE product_id = 'demo-product-iphone-15'
  AND label = 'Demo weekly deal';

UPDATE product_discounts
SET discount_type = 'percentage',
    discount_value = 20,
    start_at = now() - INTERVAL '30 minutes',
    end_at = now() + INTERVAL '1 day',
    is_flash_sale = TRUE,
    updated_at = now()
WHERE product_id = 'demo-product-air-max-270'
  AND label = 'Demo shoe flash sale';

SELECT public.catalog_refresh_product_pricing();

COMMIT;
