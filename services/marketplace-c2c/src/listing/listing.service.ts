import { BadRequestException, Injectable, NotFoundException } from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import { DatabaseService } from '../database.service';

@Injectable()
export class ListingService {
  constructor(private readonly pool: DatabaseService) {}

  private pagination(limit: number, offset: number) {
    return {
      limit: Number.isInteger(limit) && limit > 0 ? Math.min(limit, 100) : 10,
      offset: Number.isInteger(offset) && offset >= 0 ? offset : 0,
    };
  }

  async listListings(limit: number, offset: number, sellerId?: string) {
    const page = this.pagination(limit, offset);
    const result = await this.pool.query(
      `SELECT l.id, l.seller_id, s.user_id AS seller_user_id,
              s.avatar_url AS seller_avatar_url, l.title, l.description,
              l.price::text, l.currency, l.image_urls, l.is_negotiable,
              l.location, l.condition, l.status, l.created_at,
              'user_listed_c2c' AS source
       FROM c2c_listings l
       JOIN c2c_sellers s ON s.id = l.seller_id
       WHERE l.status = 'available' AND ($3::text IS NULL OR l.seller_id = $3)
       ORDER BY l.created_at DESC LIMIT $1 OFFSET $2`,
      [page.limit, page.offset, sellerId ?? null],
    );
    return result.rows;
  }

  async getListingById(id: string) {
    const result = await this.pool.query(
      `SELECT l.id, l.seller_id, s.user_id AS seller_user_id,
              s.avatar_url AS seller_avatar_url, l.title, l.description,
              l.price::text, l.currency, l.image_urls, l.is_negotiable,
              l.location, l.condition, l.status, l.created_at,
              'user_listed_c2c' AS source
       FROM c2c_listings l
       JOIN c2c_sellers s ON s.id = l.seller_id
       WHERE l.id = $1 AND l.status = 'available'`,
      [id],
    );
    if (!result.rowCount) throw new NotFoundException('C2C listing not found');
    return result.rows[0];
  }

  async createListing(userId: string, payload: Record<string, unknown>) {
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) {
      throw new BadRequestException('A listing object is required');
    }
    const title = typeof payload.title === 'string' ? payload.title.trim() : '';
    const price = typeof payload.price === 'string' || typeof payload.price === 'number'
      ? String(payload.price)
      : '';
    if (!title || title.length > 160) throw new BadRequestException('title is required and must be at most 160 characters');
    if (!/^\d+(\.\d{1,2})?$/.test(price) || Number(price) <= 0 || Number(price) > 99999999.99) {
      throw new BadRequestException('price must be a positive amount up to 99999999.99 with at most two decimal places');
    }

    const description = typeof payload.description === 'string' ? payload.description : null;
    const location = typeof payload.location === 'string' ? payload.location : null;
    const condition = typeof payload.condition === 'string' && payload.condition ? payload.condition : 'used';
    const currency = typeof payload.currency === 'string' ? payload.currency : 'Ksh';
    const isNegotiable = payload.is_negotiable === true;
    const imageUrls = Array.isArray(payload.image_urls)
      ? payload.image_urls.filter((url): url is string => typeof url === 'string')
      : [];
    if (imageUrls.length > 3) throw new BadRequestException('A listing can contain at most 3 images');
    if (imageUrls.some((url) => url.length > 2048)) throw new BadRequestException('Image URLs must be at most 2048 characters');
    if (description && description.length > 5000) throw new BadRequestException('description must be at most 5000 characters');

    const client = await this.pool.connect();
    try {
      await client.query('BEGIN');
      await client.query("SELECT set_config('app.current_user_id', $1, true)", [userId]);
      await client.query(
        `INSERT INTO c2c_sellers (id, user_id)
         VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING`,
        [randomUUID(), userId],
      );
      const sellerResult = await client.query(
        'SELECT id FROM c2c_sellers WHERE user_id = $1 FOR UPDATE',
        [userId],
      );
      const sellerId = sellerResult.rows[0]?.id;
      if (!sellerId) throw new NotFoundException('Seller account could not be created');

      const countResult = await client.query(
        'SELECT COUNT(*)::int AS count FROM c2c_listings WHERE seller_id = $1',
        [sellerId],
      );
      if (countResult.rows[0].count >= 5) {
        throw new BadRequestException('You have reached the limit of 5 listings');
      }

      const inserted = await client.query(
        `INSERT INTO c2c_listings
           (id, seller_id, title, description, price, currency, image_urls,
            is_negotiable, location, condition, status)
         VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'available')
         RETURNING id`,
        [randomUUID(), sellerId, title, description, price, currency, imageUrls, isNegotiable, location, condition],
      );
      await client.query('COMMIT');
      return this.getListingById(inserted.rows[0].id);
    } catch (error) {
      await client.query('ROLLBACK').catch(() => undefined);
      throw error;
    } finally {
      client.release();
    }
  }
}
