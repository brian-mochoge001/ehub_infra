import { INestApplicationContext } from '@nestjs/common';
import * as grpc from '@grpc/grpc-js';
import * as protoLoader from '@grpc/proto-loader';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { ListingService } from './listing/listing.service';
import { bearerToken, verifySessionToken } from './security/session';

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

/** Builds a gRPC ServiceError carrying an explicit status code. */
function grpcError(code: grpc.status, message: string): grpc.ServiceError {
  const error = new Error(message) as grpc.ServiceError;
  error.code = code;
  return error;
}

/** Maps a Nest HTTP exception (or any error) to a gRPC status. */
function toGrpcError(error: unknown): grpc.ServiceError {
  const getStatus = (error as { getStatus?: () => number })?.getStatus;
  const status = typeof getStatus === 'function' ? getStatus.call(error) : undefined;
  const code =
    status === 404
      ? grpc.status.NOT_FOUND
      : status === 400
        ? grpc.status.INVALID_ARGUMENT
        : status === 409
          ? grpc.status.ALREADY_EXISTS
          : grpc.status.INTERNAL;
  const message = error instanceof Error ? error.message : 'internal error';
  return grpcError(code, message);
}

/** Reads a single string metadata value (grpc-js may hand back a Buffer). */
function metadataValue(metadata: grpc.Metadata, key: string): string | undefined {
  const [value] = metadata.get(key);
  if (value === undefined) {
    return undefined;
  }
  return Buffer.isBuffer(value) ? value.toString('utf8') : String(value);
}

/** Resolves the authenticated user id from the incoming RPC metadata. */
function authenticatedUserId(call: grpc.ServerUnaryCall<any, any>): string | undefined {
  const header = metadataValue(call.metadata, 'authorization');
  const rawToken = bearerToken(header) ?? metadataValue(call.metadata, 'session_token');
  return verifySessionToken(rawToken)?.userId;
}

/**
 * Wraps a handler so it only runs for callers presenting a valid session token,
 * passing the authenticated user id as the first argument.
 */
function withSession<TRequest, TResponse>(
  handler: (
    userId: string,
    call: grpc.ServerUnaryCall<TRequest, TResponse>,
    callback: grpc.sendUnaryData<TResponse>,
  ) => Promise<void>,
): (call: grpc.ServerUnaryCall<TRequest, TResponse>, callback: grpc.sendUnaryData<TResponse>) => void {
  return async (call, callback) => {
    const userId = authenticatedUserId(call);
    if (!userId) {
      callback(grpcError(grpc.status.UNAUTHENTICATED, 'missing or invalid session token'));
      return;
    }
    await handler(userId, call, callback);
  };
}

function toListing(row: Record<string, any>) {
  return {
    id: row.id ?? '',
    seller_id: row.seller_id ?? '',
    seller_user_id: row.seller_user_id ?? '',
    title: row.title ?? '',
    description: row.description ?? '',
    price: row.price ?? '',
    currency: row.currency ?? '',
    image_urls: Array.isArray(row.image_urls) ? row.image_urls : [],
    is_negotiable: Boolean(row.is_negotiable),
    location: row.location ?? '',
    condition: row.condition ?? '',
    status: row.status ?? '',
    source: row.source ?? '',
    seller_avatar_url: row.seller_avatar_url ?? '',
    created_at: row.created_at ? new Date(row.created_at).toISOString() : '',
  };
}

/**
 * Starts the gRPC front-end for marketplace-c2c alongside the HTTP API. Both
 * transports delegate to the same ListingService.
 */
export async function startGrpcServer(
  app: INestApplicationContext,
  port: number,
): Promise<grpc.Server> {
  const listings = app.get(ListingService);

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
  server.addService(marketplace.MarketplaceC2CService.service, {
    listListings: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const { limit, offset, seller_id } = call.request;
        const rows = await listings.listListings(limit, offset, seller_id || undefined);
        callback(null, { listings: rows.map(toListing) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    getListing: async (
      call: grpc.ServerUnaryCall<any, any>,
      callback: grpc.sendUnaryData<any>,
    ) => {
      try {
        const row = await listings.getListingById(call.request.listing_id);
        callback(null, { listing: toListing(row) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    },
    createListing: withSession<any, any>(async (userId, call, callback) => {
      try {
        const request = call.request;
        if (request.user_id && request.user_id !== userId) {
          callback(grpcError(grpc.status.PERMISSION_DENIED, 'cannot act on behalf of another user'));
          return;
        }
        // Map explicitly so proto-loader's empty-string defaults do not override
        // the service's own defaults (currency "Ksh", condition "used").
        const payload = {
          title: request.title,
          price: request.price,
          description: request.description || undefined,
          location: request.location || undefined,
          condition: request.condition || undefined,
          currency: request.currency || undefined,
          is_negotiable: Boolean(request.is_negotiable),
          image_urls: Array.isArray(request.image_urls) ? request.image_urls : [],
        };
        const row = await listings.createListing(userId, payload);
        callback(null, { listing: toListing(row) });
      } catch (error) {
        callback(toGrpcError(error));
      }
    }),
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
