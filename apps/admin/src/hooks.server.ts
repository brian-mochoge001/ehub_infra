import type { Handle } from '@sveltejs/kit';
import { validateSession } from '$lib/server/gateway';
import { ADMIN_SESSION_COOKIE } from '$lib/server/session';

/**
 * Adds the authenticated admin to locals and enforces a same-origin check for
 * mutating requests. The session cookie itself is never exposed to client code.
 */
export const handle: Handle = async ({ event, resolve }) => {
	event.locals.user = null;

	const token = event.cookies.get(ADMIN_SESSION_COOKIE);
	if (token && !event.url.pathname.startsWith('/_app/')) {
		try {
			const result = await validateSession(token);
			if (result.valid && result.user_id) {
				event.locals.user = { id: result.user_id, roles: result.roles ?? [] };
			} else {
				event.cookies.delete(ADMIN_SESSION_COOKIE, { path: '/' });
			}
		} catch (error) {
			// A gateway outage must not log the reviewer out; page loads surface
			// the actionable gateway error instead.
			console.error('admin session validation failed', error);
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
