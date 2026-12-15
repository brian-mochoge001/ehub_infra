import { Injectable, NotFoundException, OnModuleDestroy } from '@nestjs/common';
import { DatabaseService } from '../database.service';

export interface ProductFilters {
  categoryId?: string;
  /** Include products in every descendant category. Defaults to false at this layer. */
  includeDescendants?: boolean;
  brandId?: string;
  modelId?: string;
  search?: string;
  onSale?: boolean;
  /** Scheduled discount that is not a flash sale. */
  normalSale?: boolean;
  flashSale?: boolean;
  featured?: boolean;
  minPrice?: number;
  maxPrice?: number;
  /** newest | featured | price_asc | price_desc | rating | discount */
  sort?: string;
}

export interface ProductPage {
  products: Record<string, any>[];
  total: number;
}

const PRODUCT_SELECT = `
  SELECT p.id, p.business_id, bz.name AS business_name, p.name, p.description,
         p.price::text, p.original_price::text, p.currency, p.stock_quantity,
         p.category_id, c.name AS category_name,
         public.catalog_category_path(p.category_id) AS category_path,
         p.brand_id, br.name AS brand_name, br.logo_url AS brand_logo_url,
         p.model_id, pm.name AS model_name, pm.image_url AS model_image_url,
         p.image_urls, p.rating::text, p.review_count, p.is_featured,
         p.is_flash_sale, p.is_on_sale, p.discount_percentage::text,
         p.discount_start_at, p.discount_end_at, p.created_at, p.updated_at,
         'in_house_marketplace' AS source
  FROM products p
  LEFT JOIN businesses bz ON bz.id = p.business_id
  LEFT JOIN categories c ON c.id = p.category_id
  LEFT JOIN brands br ON br.id = p.brand_id
  LEFT JOIN product_models pm ON pm.id = p.model_id
`;

const PRODUCT_FROM = `
  FROM products p
  LEFT JOIN categories c ON c.id = p.category_id
  LEFT JOIN brands br ON br.id = p.brand_id
  LEFT JOIN product_models pm ON pm.id = p.model_id
`;

@Injectable()
export class ProductService implements OnModuleDestroy {
  private refreshTimer?: NodeJS.Timeout;
  private lastPricingRefresh = 0;

  constructor(private readonly pool: DatabaseService) {
    // Promotions start and end on wall-clock time. Refreshing the denormalised
    // price in the background keeps the legacy cart/checkout consistent even
    // when no catalogue request is in flight.
    void this.refreshPricing(true);
    this.refreshTimer = setInterval(() => void this.refreshPricing(), 60_000);
    this.refreshTimer.unref?.();
  }

  onModuleDestroy() {
    if (this.refreshTimer) clearInterval(this.refreshTimer);
  }

  private pagination(limit: number, offset: number) {
    return {
      limit: Number.isInteger(limit) && limit > 0 ? Math.min(limit, 100) : 10,
      offset: Number.isInteger(offset) && offset >= 0 ? offset : 0,
    };
  }

  private async refreshPricing(force = false) {
    const now = Date.now();
    if (!force && now - this.lastPricingRefresh < 30_000) return;
    this.lastPricingRefresh = now;
    try {
      await this.pool.query('SELECT public.catalog_refresh_product_pricing()');
    } catch (error) {
      // The refresh function is installed by the marketplace migration. Keep
      // the read surface usable (with the last effective price) until it is
      // applied rather than failing every catalogue request.
      console.warn('catalog pricing refresh failed:', (error as Error).message);
    }
  }

  private buildWhere(filters: ProductFilters, args: unknown[]) {
    const add = (value: unknown) => {
      args.push(value);
      return `$${args.length}`;
    };
    const conditions = ['p.is_active = TRUE'];

    if (filters.categoryId) {
      if (filters.includeDescendants) {
        conditions.push(`EXISTS (
          WITH RECURSIVE descendants AS (
            SELECT id, 0 AS depth FROM categories WHERE id = ${add(filters.categoryId)}
            UNION ALL
            SELECT child.id, parent.depth + 1
            FROM categories child
            JOIN descendants parent ON child.parent_id = parent.id
            WHERE parent.depth < 12
          )
          SELECT 1 FROM descendants WHERE descendants.id = p.category_id
        )`);
      } else {
        conditions.push(`p.category_id = ${add(filters.categoryId)}`);
      }
    }

    if (filters.brandId) conditions.push(`p.brand_id = ${add(filters.brandId)}`);
    if (filters.modelId) conditions.push(`p.model_id = ${add(filters.modelId)}`);

    const search = filters.search?.trim();
    if (search) {
      const pattern = add(`%${search}%`);
      conditions.push(`(
        p.name ILIKE ${pattern}
        OR COALESCE(p.description, '') ILIKE ${pattern}
        OR COALESCE(c.name, '') ILIKE ${pattern}
        OR COALESCE(br.name, '') ILIKE ${pattern}
        OR COALESCE(pm.name, '') ILIKE ${pattern}
      )`);
    }

    if (filters.onSale) conditions.push('p.is_on_sale = TRUE');
    if (filters.normalSale) conditions.push('p.is_on_sale = TRUE AND p.is_flash_sale = FALSE');
    if (filters.flashSale) conditions.push('p.is_flash_sale = TRUE AND p.is_on_sale = TRUE');
    if (filters.featured) conditions.push('p.is_featured = TRUE');

    if (typeof filters.minPrice === 'number' && Number.isFinite(filters.minPrice)) {
      conditions.push(`p.price >= ${add(filters.minPrice)}`);
    }
    if (typeof filters.maxPrice === 'number' && Number.isFinite(filters.maxPrice)) {
      conditions.push(`p.price <= ${add(filters.maxPrice)}`);
    }

    return conditions.join(' AND ');
  }

  private orderBy(sort?: string) {
    switch (sort) {
      case 'newest':
        return 'p.created_at DESC';
      case 'price_asc':
        return 'p.price ASC, p.created_at DESC';
      case 'price_desc':
        return 'p.price DESC, p.created_at DESC';
      case 'rating':
        return 'p.rating DESC NULLS LAST, p.review_count DESC, p.created_at DESC';
      case 'discount':
        return 'p.discount_percentage DESC NULLS LAST, p.created_at DESC';
      case 'featured':
      default:
        return 'p.is_featured DESC, p.created_at DESC';
    }
  }

  async listProducts(filters: ProductFilters, limit: number, offset: number): Promise<ProductPage> {
    await this.refreshPricing();
    const page = this.pagination(limit, offset);
    const args: unknown[] = [];
    const where = this.buildWhere(filters, args);

    const countArgs = [...args];
    const countResult = await this.pool.query(
      `SELECT COUNT(*)::int AS total ${PRODUCT_FROM} WHERE ${where}`,
      countArgs,
    );

    const pageArgs = [...args, page.limit, page.offset];
    const result = await this.pool.query(
      `${PRODUCT_SELECT} WHERE ${where}
       ORDER BY ${this.orderBy(filters.sort)}
       LIMIT $${pageArgs.length - 1} OFFSET $${pageArgs.length}`,
      pageArgs,
    );

    return {
      products: result.rows,
      total: countResult.rows[0]?.total ?? 0,
    };
  }

  async getFeaturedProducts(limit: number, offset: number) {
    const page = await this.listProducts({ featured: true, sort: 'featured' }, limit, offset);
    return page.products;
  }

  async getFlashSaleProducts(limit: number, offset: number) {
    const page = await this.listProducts({ flashSale: true, sort: 'discount' }, limit, offset);
    return page.products;
  }

  async listCategories() {
    const result = await this.pool.query(
      `WITH RECURSIVE tree AS (
         SELECT id, name, description, image_url, parent_id, sort_order, is_active,
                created_at, updated_at, 0 AS level, name::text AS path
         FROM categories
         WHERE parent_id IS NULL AND is_active = TRUE

         UNION ALL

         SELECT c.id, c.name, c.description, c.image_url, c.parent_id, c.sort_order,
                c.is_active, c.created_at, c.updated_at, tree.level + 1,
                tree.path || ' / ' || c.name
         FROM categories c
         JOIN tree ON c.parent_id = tree.id
         WHERE c.is_active = TRUE AND tree.level < 12
       ),
       descendants AS (
         SELECT id AS ancestor_id, id AS category_id, 0 AS depth
         FROM categories
         WHERE is_active = TRUE

         UNION ALL

         SELECT d.ancestor_id, c.id, d.depth + 1
         FROM categories c
         JOIN descendants d ON c.parent_id = d.category_id
         WHERE c.is_active = TRUE AND d.depth < 12
       ),
       counts AS (
         SELECT d.ancestor_id AS category_id, COUNT(p.id) AS product_count
         FROM descendants d
         JOIN products p ON p.category_id = d.category_id AND p.is_active = TRUE
         GROUP BY d.ancestor_id
       )
       SELECT tree.*, COALESCE(counts.product_count, 0)::int AS product_count
       FROM tree
       LEFT JOIN counts ON counts.category_id = tree.id
       ORDER BY tree.path ASC`,
    );
    return result.rows;
  }

  async listBrands(categoryId?: string, includeDescendants = true) {
    const args: unknown[] = [];
    const conditions = ['br.is_active = TRUE'];

    if (categoryId) {
      args.push(categoryId);
      if (includeDescendants) {
        conditions.push(`EXISTS (
          WITH RECURSIVE descendants AS (
            SELECT id, 0 AS depth FROM categories WHERE id = $1
            UNION ALL
            SELECT child.id, parent.depth + 1
            FROM categories child
            JOIN descendants parent ON child.parent_id = parent.id
            WHERE parent.depth < 12
          )
          SELECT 1
          FROM products p
          JOIN descendants d ON d.id = p.category_id
          WHERE p.brand_id = br.id AND p.is_active = TRUE
        )`);
      } else {
        conditions.push(`EXISTS (
          SELECT 1 FROM products p
          WHERE p.brand_id = br.id AND p.category_id = $1 AND p.is_active = TRUE
        )`);
      }
    }

    const result = await this.pool.query(
      `SELECT br.id, br.name, br.logo_url, br.category_id,
              COUNT(p.id)::int AS product_count
       FROM brands br
       LEFT JOIN products p ON p.brand_id = br.id AND p.is_active = TRUE
       WHERE ${conditions.join(' AND ')}
       GROUP BY br.id, br.name, br.logo_url, br.category_id
       ORDER BY br.name ASC`,
      args,
    );
    return result.rows;
  }

  async listModels(brandId?: string, categoryId?: string) {
    const args: unknown[] = [];
    const conditions = ['pm.is_active = TRUE', 'br.is_active = TRUE'];

    if (brandId) {
      args.push(brandId);
      conditions.push(`pm.brand_id = $${args.length}`);
    }

    if (categoryId) {
      args.push(categoryId);
      const categoryParam = `$${args.length}`;
      conditions.push(`EXISTS (
        WITH RECURSIVE descendants AS (
          SELECT id, 0 AS depth FROM categories WHERE id = ${categoryParam}
          UNION ALL
          SELECT child.id, parent.depth + 1
          FROM categories child
          JOIN descendants parent ON child.parent_id = parent.id
          WHERE parent.depth < 12
        )
        SELECT 1
        FROM products p
        JOIN descendants d ON d.id = p.category_id
        WHERE p.model_id = pm.id AND p.is_active = TRUE
      )`);
    }

    const result = await this.pool.query(
      `SELECT pm.id, pm.name, pm.brand_id, br.name AS brand_name, pm.image_url,
              COUNT(p.id)::int AS product_count
       FROM product_models pm
       JOIN brands br ON br.id = pm.brand_id
       LEFT JOIN products p ON p.model_id = pm.id AND p.is_active = TRUE
       WHERE ${conditions.join(' AND ')}
       GROUP BY pm.id, pm.name, pm.brand_id, br.name, pm.image_url
       ORDER BY br.name ASC, pm.name ASC`,
      args,
    );
    return result.rows;
  }

  async getProductById(id: string) {
    await this.refreshPricing();
    const result = await this.pool.query(
      `${PRODUCT_SELECT} WHERE p.id = $1 AND p.is_active = TRUE`,
      [id],
    );
    if (!result.rowCount) throw new NotFoundException('Product not found');
    return result.rows[0];
  }
}
