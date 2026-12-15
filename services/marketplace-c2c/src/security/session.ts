import { createHmac, timingSafeEqual } from 'node:crypto';

export type SessionClaims = {
  userId: string;
};

type RawJwtClaims = {
  user_id?: string;
  sub?: string;
  exp?: number;
};

const DEV_SECRET = 'ehub-dev-secret-change-me';

function isProduction(): boolean {
  return process.env.GO_ENV === 'production' || process.env.NODE_ENV === 'production';
}

/**
 * Verifies an HS256 session JWT issued by services/auth-service. This is the
 * TypeScript counterpart of packages/platform/auth (Go) so both stacks validate
 * the same tokens with the same rules: HS256 only, unexpired, signed with the
 * shared secret.
 *
 * Returns the authenticated user id, or null when the token is absent,
 * malformed, expired or signed with the wrong key.
 */
export function verifySessionToken(token: string | undefined | null): SessionClaims | null {
  if (!token) {
    return null;
  }
  const secret = process.env.JWT_SECRET ?? DEV_SECRET;
  if (secret === DEV_SECRET && isProduction()) {
    return null;
  }

  const segments = token.split('.');
  if (segments.length !== 3) {
    return null;
  }

  try {
    const header = JSON.parse(Buffer.from(segments[0], 'base64url').toString('utf8'));
    const claims = JSON.parse(Buffer.from(segments[1], 'base64url').toString('utf8')) as RawJwtClaims;
    if (header.alg !== 'HS256' || !claims.exp || claims.exp <= Math.floor(Date.now() / 1000)) {
      return null;
    }

    const expected = createHmac('sha256', secret).update(`${segments[0]}.${segments[1]}`).digest();
    const supplied = Buffer.from(segments[2], 'base64url');
    if (expected.length !== supplied.length || !timingSafeEqual(expected, supplied)) {
      return null;
    }

    const userId = claims.user_id ?? claims.sub;
    return userId ? { userId } : null;
  } catch {
    return null;
  }
}

/** Extracts the bearer token from an Authorization header value. */
export function bearerToken(header: string | undefined | null): string | undefined {
  return header?.match(/^Bearer\s+(.+)$/i)?.[1];
}
