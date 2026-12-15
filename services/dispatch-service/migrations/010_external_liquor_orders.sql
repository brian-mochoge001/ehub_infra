-- Dispatch stores liquor orders as service-owned snapshots. These order ids
-- intentionally need not exist in the legacy public.orders table.
ALTER TABLE deliveries
    DROP CONSTRAINT IF EXISTS deliveries_order_id_fkey,
    DROP CONSTRAINT IF EXISTS deliveries_parent_order_id_fkey;

COMMENT ON COLUMN deliveries.order_id IS
    'Source order id. Legacy marketplace ids and separately-owned liquor ids are accepted.';
COMMENT ON COLUMN deliveries.parent_order_id IS
    'Checkout-group id, or the liquor order id for a single-store alcohol order.';

