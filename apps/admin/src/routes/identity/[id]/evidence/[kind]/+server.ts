import { error } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { requireAdmin } from '$lib/server/auth';
import { GatewayError, gatewayBytes } from '$lib/server/gateway';

/**
 * Private evidence proxy. The browser only sees an admin-authenticated path on
 * this app; the gateway token and service URL remain server-side.
 */
export const GET: RequestHandler = async ({ params, locals, cookies }) => {
	const token = requireAdmin(locals, cookies);
	try {
		const result = await gatewayBytes(
			`/admin/identity/verifications/${encodeURIComponent(params.id)}/evidence/${encodeURIComponent(params.kind)}`,
			token
		);
		return new Response(result.data, {
			headers: {
				'Content-Type': result.contentType,
				'Cache-Control': 'no-store',
				'Content-Disposition': 'inline',
				'X-Content-Type-Options': 'nosniff'
			}
		});
	} catch (err) {
		if (err instanceof GatewayError) {
			error(err.status === 404 ? 404 : err.status, err.message);
		}
		error(500, 'Could not load identity evidence');
	}
};
