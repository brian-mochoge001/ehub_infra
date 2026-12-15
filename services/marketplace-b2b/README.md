# Marketplace B2B

The B2B marketplace exposes the platform-managed product catalog as a read-only
surface. Products remain linked to their owning business and use the legacy
`products`, `categories`, `brands`, and `product_models` tables. Scheduled
promotions are applied by the `catalog_refresh_product_pricing` SECURITY DEFINER
function, which keeps `products.price` aligned with the effective sale price for
the monolith cart and checkout.

## Configuration

Set `DATABASE_URL` to the shared PostgreSQL database connection string. The service listens on HTTP port `9005` (gRPC `9105`) by default; override them with `PORT` and `GRPC_PORT`.

## Routes

All routes are under `/api/v1`:

- `GET /products?limit=10&offset=0` lists products. It accepts `category_id`,
  `include_descendants` (defaults to true when a category is supplied),
  `brand_id`, `model_id`, `q`/`search`, `on_sale`, `normal_sale`,
  `flash_sale`/`is_flash_sale`, `featured`/`is_featured`, `min_price`,
  `max_price` and `sort` (`featured`, `newest`, `price_asc`, `price_desc`,
  `rating`, `discount`).
- `GET /products/categories` and `GET /categories` list the category tree.
- `GET /products/brands?category_id=<id>` lists brands, optionally scoped to a
  category subtree.
- `GET /products/models?brand_id=<id>&category_id=<id>` lists product models.
- `GET /products/featured` and `GET /featured-products` list featured products.
- `GET /products/flash-sale` and `GET /products/flash-sales` list live flash
  sales.
- `GET /products/:id` returns one product.

The app reaches this service through the gateway over gRPC; these HTTP routes
are useful for local debugging. Collection responses are arrays to preserve the
existing HTTP contract. `limit` is capped at 100.

## Promotions

Scheduled deals live in `product_discounts` (`start_at`/`end_at`,
`discount_type`, `discount_value`, `is_flash_sale`). The
`catalog_refresh_product_pricing` function recalculates
`products.price`/`original_price`/`is_on_sale`/`discount_percentage` and the
discount window; `discount_percentage` and `is_flash_sale` on `products` are
derived values, not the source of truth.

## Run

From the repository root, install workspace dependencies and run `npm --workspace services/marketplace-b2b run build` or `npm --workspace services/marketplace-b2b start`.
