import type { Handle } from '@sveltejs/kit';
import type { GatewayUser } from '$lib/estay-types';
import { validateSession } from '$lib/server/gateway';
import { SESSION_COOKIE } from '$lib/server/session';

/**
 * Adds the authenticated user to locals and enforces a same-origin check for
 * mutating requests. The session cookie itself is never exposed to client code.
 */
export const handle: Handle = async ({ event, resolve }) => {
	event.locals.user = null;

	const token = event.cookies.get(SESSION_COOKIE);
	if (token && !event.url.pathname.startsWith('/_app/')) {
		try {
			const result = await validateSession(token);
			if (result.valid && result.user_id) {
				event.locals.user = { id: result.user_id, roles: result.roles ?? [] } satisfies GatewayUser;
			} else {
				event.cookies.delete(SESSION_COOKIE, { path: '/' });
			}
		} catch (error) {
			// A gateway outage must not log the host out; keep the cookie and let
			// the page show an actionable error.
			console.error('merchant session validation failed', error);
		}
	}

	if (!['GET', 'HEAD', 'OPTIONS'].includes(event.request.method)) {
		const origin = event.request.headers.get('origin');
		if (origin && origin !== event.url.origin) {
			return new Response('Cross-site request forbidden', { status: 403 });
		}
	}

	return resolve(event);
};
