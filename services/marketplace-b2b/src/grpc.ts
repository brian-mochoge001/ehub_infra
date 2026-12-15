import { INestApplicationContext } from '@nestjs/common';
import * as grpc from '@grpc/grpc-js';
import * as protoLoader from '@grpc/proto-loader';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { ProductService } from './product/product.service';

/**
 * The generated Go bindings for this contract live in packages/proto; the
 * NestJS server loads the same .proto at runtime via @grpc/proto-loader so the
 * two stacks always share one source of truth.
 */
function resolveProtoPath(): string {
  const candidates = [
    join(process.cwd(), '..', '..', 'proto', 'marketplace', 'marketplace.proto'),
    join(__dirname, '..', '..', '..', 'proto', 'marketplace', 'marketplace.proto'),
  ];
  for (const candidate of candidates) {
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error('marketplace.proto could not be located');
}

/** Maps a Nest HTTP exception (or any error) to a gRPC status. */
function toGrpcError(error: unknown): Error {
  const getStatus = (error as { getStatus?: () => number })?.getStatus;
  const status = typeof getStatus === 'function' ? getStatus.call(error) : undefined;
  const code =
    status === 404
      ? grpc.status.NOT_FOUND
      : status === 400
        ? grpc.status.INVALID_ARGUMENT
        : grpc.status.INTERNAL;
  const message = error instanceof Error ? error.message : 'internal error';
  const grpcError = new Error(message) as grpc.ServiceError;
  grpcError.code = code;
  return grpcError;
}

function toProduct(row: Record<string, any>) {
  return {
    id: row.id ?? '',
    business_id: row.business_id ?? '',
    name: row.name ?? '',
    description: row.description ?? '',
    price: row.price ?? '',
    currency: row.currency ?? '',
    stock_quantity: row.stock_quantity ?? 0,
    category_id: row.category_id ?? '',
    category_name: row.category_name ?? '',
    image_urls: Array.isArray(row.image_urls) ? row.image_urls : [],
    rating: row.rating ?? '',
    review_count: row.review_count ?? 0,
    is_featured: Boolean(row.is_featured),
    is_flash_sale: Boolean(row.is_flash_sale),
    discount_percentage: row.discount_percentage ?? '',
    source: row.source ?? '',
    brand_id: row.brand_id ?? '',
    model_id: row.model_id ?? '',
    brand_name: row.brand_name ?? '',
    model_name: row.model_name ?? '',
    created_at: row.created_at ? new Date(row.created_at).toISOString() : '',
    updated_at: row.updated_at ? new Date(row.updated_at).toISOString() : '',
    original_price: row.original_price ?? '',
    business_name: row.business_name ?? '',
    category_path: row.category_path ?? '',
    is_on_sale: Boolean(row.is_on_sale),
    discount_start_at: row.discount_start_at
      ? new Date(row.discount_start_at).toISOString()
      : '',
    discount_end_at: row.discount_end_at ? new Date(row.discount_end_at).toISOString() : '',
    brand_logo_url: row.brand_logo_url ?? '',
    model_image_url: row.model_image_url ?? '',
  };
}

function toCategory(row: Record<string, any>) {
  return {
    id: row.id ?? '',
    name: row.name ?? '',
    description: row.description ?? '',
    image_url: row.image_url ?? '',
    parent_id: row.parent_id ?? '',
    created_at: row.created_at ? new Date(row.created_at).toISOString() : '',
    updated_at: row.updated_at ? new Date(row.updated_at).toISOString() : '',
    sort_order: row.sort_order ?? 0,
    level: row.level ?? 0,
    path: row.path ?? '',
    product_count: row.product_count ?? 0,
  };
}

function toBrand(row: Record<string, any>) {
  return {
    id: row.id ?? '',
    name: row.name ?? '',
    logo_url: row.logo_url ?? '',
    category_id: row.category_id ?? '',
    product_count: row.product_count ?? 0,
  };
}

function toModel(row: Record<string, any>) {
  return {
    id: row.id ?? '',
    name: row.name ?? '',
    brand_id: row.brand_id ?? '',
    brand_name: row.brand_name ?? '',
    image_url: row.image_url ?? '',
    product_count: row.product_count ?? 0,
  };
}

function optionalNumber(value: unknown): number | undefined {
  if (value === undefined || value === null || value === '') return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

/**
 * Starts the gRPC front-end for marketplace-b2b alongside the HTTP API. Both
 * transports delegate to the same ProductService.
 */
export async function startGrpcServer(
  app: INestApplicationContext,
  port: number,
): Promise<grpc.Server> {
  const products = app.get(ProductService);

  const definition = protoLoader.loadSync(resolveProtoPath(), {
    keepCase: true,
    longs: String,
    enums: String,
    defaults: true,
    oneofs: true,
  });
  const descriptor = grpc.loadPackageDefinition(definition) as any;
  const marketplace = descriptor.marketplace;

  const server = new grpc.Server();
  server.addService(marketplace.MarketplaceB2BService.service, {
    listProducts: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const request = call.request;
        const page = await products.listProducts(
          {
            categoryId: request.category_id || undefined,
            includeDescendants: Boolean(request.include_descendants),
            brandId: request.brand_id || undefined,
            modelId: request.model_id || undefined,
            search: request.search || undefined,
            onSale: Boolean(request.on_sale),
            normalSale: Boolean(request.normal_sale),
            flashSale: Boolean(request.is_flash_sale),
            featured: Boolean(request.is_featured),
            minPrice: optionalNumber(request.min_price),
            maxPrice: optionalNumber(request.max_price),
            sort: request.sort || undefined,
          },
          request.limit,
          request.offset,
        );
        callback(null, {
          products: page.products.map(toProduct),
          total: page.total,
        });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    getProduct: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const row = await products.getProductById(call.request.product_id);
        callback(null, { product: toProduct(row) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    listCategories: async (
      _call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const rows = await products.listCategories();
        callback(null, { categories: rows.map(toCategory) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    listBrands: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const rows = await products.listBrands(
          call.request.category_id || undefined,
          Boolean(call.request.include_descendants),
        );
        callback(null, { brands: rows.map(toBrand) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    listModels: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const rows = await products.listModels(
          call.request.brand_id || undefined,
          call.request.category_id || undefined,
        );
        callback(null, { models: rows.map(toModel) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
  });

  await new Promise<void>((resolve, reject) => {
    server.bindAsync(`0.0.0.0:${port}`, grpc.ServerCredentials.createInsecure(), (error) => {
      if (error) {
        reject(error);
      } else {
        resolve();
      }
    });
  });
  server.start();

  return server;
}
