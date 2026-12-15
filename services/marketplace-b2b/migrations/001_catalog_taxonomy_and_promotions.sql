-- ============================================================================
-- Marketplace B2B: catalogue taxonomy and scheduled promotions
-- ----------------------------------------------------------------------------
-- The legacy catalogue already has categories (parent_id), brands and models,
-- but it only supports a shallow tree, has no effective sale price, and treats
-- flash sales as a permanent boolean. This migration makes the in-house
-- catalogue navigable to any depth and gives discounts a real start/end window.
--
-- Effective pricing is denormalised back onto products so the legacy monolith
-- (cart/checkout) and the B2B read surface agree on the price the customer pays.
-- The refresh function is SECURITY DEFINER so the B2B runtime role can stay
-- read-only; it only needs EXECUTE, which infra/db/contracts.sql grants.
--
-- Apply to an existing database with:
--   docker cp services/marketplace-b2b/migrations/001_catalog_taxonomy_and_promotions.sql \
--     ehub_postgres:/tmp/001_catalog_taxonomy_and_promotions.sql
--   docker exec ehub_postgres psql -U user -d ehub_db -v ON_ERROR_STOP=1 \
--     -f /tmp/001_catalog_taxonomy_and_promotions.sql
-- ============================================================================

-- ----------------------------------------------------------------------------
-- 1. Category tree
-- ----------------------------------------------------------------------------
-- A global UNIQUE(name) prevents "Accessories" existing under both Electronics
-- and Fashion. Keep names unique per parent instead.
ALTER TABLE categories
    ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE categories DROP CONSTRAINT IF EXISTS categories_name_key;
DROP INDEX IF EXISTS categories_name_key;

CREATE UNIQUE INDEX IF NOT EXISTS categories_parent_name_unique
    ON categories ((COALESCE(parent_id, '')), lower(name));

CREATE INDEX IF NOT EXISTS categories_parent_sort_idx
    ON categories (parent_id, sort_order, name);

ALTER TABLE brands
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE product_models
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE;

CREATE INDEX IF NOT EXISTS brands_category_idx
    ON brands (category_id);

CREATE INDEX IF NOT EXISTS product_models_brand_idx
    ON product_models (brand_id);

CREATE INDEX IF NOT EXISTS brands_active_idx
    ON brands (is_active, name);

CREATE INDEX IF NOT EXISTS product_models_active_idx
    ON product_models (is_active, brand_id, name);

-- ----------------------------------------------------------------------------
-- 2. Product pricing and visibility
-- ----------------------------------------------------------------------------
ALTER TABLE products
    ADD COLUMN IF NOT EXISTS original_price NUMERIC(10, 2),
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS is_on_sale BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS discount_start_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN IF NOT EXISTS discount_end_at TIMESTAMP WITH TIME ZONE;

-- Product prices are quoted in KES throughout the consumer catalogue. The
-- legacy schema defaulted to "Ksh"; normalise both the default and existing rows.
ALTER TABLE products ALTER COLUMN currency SET DEFAULT 'KES';
UPDATE products
SET currency = 'KES'
WHERE currency IS NULL OR upper(currency) IN ('KSH', 'KSHS');

-- Preserve the pre-migration price as the list price. If the legacy row already
-- carried a percentage discount, reconstruct the list price from the sale price
-- so applying the same percentage again does not double-discount it.
UPDATE products
SET original_price = CASE
        WHEN discount_percentage > 0 AND discount_percentage < 100
            THEN ROUND(price / (1 - discount_percentage / 100.0), 2)
        ELSE price
    END
WHERE original_price IS NULL;

ALTER TABLE products ALTER COLUMN original_price SET NOT NULL;

CREATE INDEX IF NOT EXISTS products_category_active_idx
    ON products (category_id, is_active);

CREATE INDEX IF NOT EXISTS products_brand_active_idx
    ON products (brand_id, is_active);

CREATE INDEX IF NOT EXISTS products_model_active_idx
    ON products (model_id, is_active);

CREATE INDEX IF NOT EXISTS products_sale_idx
    ON products (is_on_sale, is_flash_sale, discount_end_at);

-- ----------------------------------------------------------------------------
-- 3. Scheduled promotions
-- ----------------------------------------------------------------------------
ALTER TABLE product_discounts
    ADD COLUMN IF NOT EXISTS is_flash_sale BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS label TEXT;

CREATE INDEX IF NOT EXISTS product_discounts_window_idx
    ON product_discounts (product_id, start_at, end_at);

-- Backfill legacy percentage discounts that had no schedule. They stay
-- open-ended until an operator sets an end date. The NOT EXISTS guard makes the
-- migration safe to re-run.
INSERT INTO product_discounts
    (product_id, discount_type, discount_value, start_at, end_at, is_flash_sale)
SELECT p.id, 'percentage', p.discount_percentage, now(), NULL, p.is_flash_sale
FROM products p
WHERE p.discount_percentage > 0
  AND p.discount_percentage < 100
  AND NOT EXISTS (
      SELECT 1 FROM product_discounts pd WHERE pd.product_id = p.id
  );

-- ----------------------------------------------------------------------------
-- 4. Category path helper
-- ----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION public.catalog_category_path(target_category_id TEXT)
RETURNS TEXT
LANGUAGE sql
STABLE
SET search_path = public, pg_temp
AS $$
    WITH RECURSIVE chain AS (
        SELECT id, name, parent_id, 0 AS depth
        FROM categories
        WHERE id = target_category_id

        UNION ALL

        SELECT c.id, c.name, c.parent_id, chain.depth + 1
        FROM categories c
        JOIN chain ON c.id = chain.parent_id
        WHERE chain.depth < 12
    )
    SELECT string_agg(name, ' / ' ORDER BY depth DESC)
    FROM chain;
$$;

-- ----------------------------------------------------------------------------
-- 5. Effective-price refresh
-- ----------------------------------------------------------------------------
-- Picks the strongest active promotion for a product: flash sales first, then
-- the largest discount. The function writes products.price, which is the price
-- the monolith's cart/checkout already reads.
CREATE OR REPLACE FUNCTION public.catalog_refresh_product_pricing(
    target_product_id TEXT DEFAULT NULL
)
RETURNS VOID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    product_row RECORD;
    active_discount RECORD;
    base_price NUMERIC(10, 2);
    effective_price NUMERIC(10, 2);
    effective_percentage NUMERIC(5, 2);
    has_discount BOOLEAN;
    previous_refreshing TEXT;
BEGIN
    -- The product trigger must not treat our own price rewrite as an operator
    -- changing the list price. Save the previous value so nested calls restore
    -- the caller's state rather than clearing it.
    previous_refreshing := current_setting('catalog.refreshing', true);
    PERFORM set_config('catalog.refreshing', 'on', true);

    FOR product_row IN
        SELECT p.id, COALESCE(p.original_price, p.price) AS base_price
        FROM products p
        WHERE (target_product_id IS NOT NULL AND p.id = target_product_id)
           OR (
               target_product_id IS NULL
               AND (
                   p.is_on_sale
                   OR p.is_flash_sale
                   OR p.discount_percentage > 0
                   OR p.discount_start_at IS NOT NULL
                   OR p.discount_end_at IS NOT NULL
                   OR EXISTS (
                       SELECT 1 FROM product_discounts pd WHERE pd.product_id = p.id
                   )
               )
           )
    LOOP
        base_price := COALESCE(product_row.base_price, 0);

        SELECT pd.*
        INTO active_discount
        FROM product_discounts pd
        WHERE pd.product_id = product_row.id
          AND COALESCE(pd.start_at, '-infinity'::timestamptz) <= now()
          AND COALESCE(pd.end_at, 'infinity'::timestamptz) > now()
        ORDER BY pd.is_flash_sale DESC,
                 CASE
                     WHEN lower(pd.discount_type) IN ('fixed', 'amount', 'flat')
                         THEN GREATEST(pd.discount_value, 0) / NULLIF(base_price, 0)
                     ELSE GREATEST(pd.discount_value, 0) / 100.0
                 END DESC NULLS LAST,
                 pd.start_at DESC NULLS LAST
        LIMIT 1;

        IF active_discount.id IS NULL OR base_price <= 0 THEN
            effective_price := base_price;
            effective_percentage := 0;
            has_discount := FALSE;
        ELSE
            effective_price := CASE
                WHEN lower(active_discount.discount_type) IN ('fixed', 'amount', 'flat')
                    THEN base_price - GREATEST(active_discount.discount_value, 0)
                ELSE base_price * (1 - GREATEST(active_discount.discount_value, 0) / 100.0)
            END;
            effective_price := GREATEST(ROUND(effective_price, 2), 0.01);
            effective_percentage := ROUND((1 - effective_price / base_price) * 100.0, 2);
            has_discount := effective_price < base_price;
        END IF;

        UPDATE products
        SET price = CASE WHEN has_discount THEN effective_price ELSE base_price END,
            original_price = base_price,
            is_on_sale = has_discount,
            is_flash_sale = CASE
                WHEN has_discount THEN COALESCE(active_discount.is_flash_sale, FALSE)
                ELSE FALSE
            END,
            discount_percentage = effective_percentage,
            discount_start_at = CASE WHEN has_discount THEN active_discount.start_at ELSE NULL END,
            discount_end_at = CASE WHEN has_discount THEN active_discount.end_at ELSE NULL END
        WHERE id = product_row.id;
    END LOOP;

    PERFORM set_config('catalog.refreshing', COALESCE(previous_refreshing, 'off'), true);
END;
$$;

-- SECURITY DEFINER functions are executable by PUBLIC by default. The refresh
-- writes product prices, so only the migration role and the B2B runtime role
-- (granted in infra/db/contracts.sql) may invoke it.
REVOKE ALL ON FUNCTION public.catalog_refresh_product_pricing(TEXT) FROM PUBLIC;

-- A product's list price is whatever price it was inserted with. On an operator
-- UPDATE, a changed price without an explicit original_price also becomes the
-- new list price. Refreshes are exempt via the session flag above.
CREATE OR REPLACE FUNCTION public.catalog_products_price_trigger()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.original_price IS NULL THEN
        NEW.original_price := NEW.price;
    END IF;

    IF TG_OP = 'UPDATE'
       AND NEW.price IS DISTINCT FROM OLD.price
       AND NEW.original_price IS NOT DISTINCT FROM OLD.original_price
       AND COALESCE(current_setting('catalog.refreshing', true), 'off') <> 'on'
    THEN
        NEW.original_price := NEW.price;
    END IF;

    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS catalog_products_price_trigger ON products;
CREATE TRIGGER catalog_products_price_trigger
    BEFORE INSERT OR UPDATE OF price, original_price ON products
    FOR EACH ROW
    EXECUTE FUNCTION public.catalog_products_price_trigger();

CREATE OR REPLACE FUNCTION public.catalog_product_discounts_trigger()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM public.catalog_refresh_product_pricing(OLD.product_id);
        RETURN OLD;
    END IF;

    -- A discount can be reassigned to another product. Refresh the old product
    -- as well so it does not keep a stale effective price.
    IF TG_OP = 'UPDATE' AND OLD.product_id IS DISTINCT FROM NEW.product_id THEN
        PERFORM public.catalog_refresh_product_pricing(OLD.product_id);
    END IF;

    PERFORM public.catalog_refresh_product_pricing(NEW.product_id);
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS catalog_product_discounts_trigger ON product_discounts;
CREATE TRIGGER catalog_product_discounts_trigger
    AFTER INSERT OR UPDATE OR DELETE ON product_discounts
    FOR EACH ROW
    EXECUTE FUNCTION public.catalog_product_discounts_trigger();

-- Normalise existing rows immediately.
SELECT public.catalog_refresh_product_pricing();
