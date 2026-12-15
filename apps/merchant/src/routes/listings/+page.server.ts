import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession, withListingArrays } from '$lib/server/estay';
import type { Listing } from '$lib/estay-types';

export const load: PageServerLoad = async ({ locals, cookies, url }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);
	const status = url.searchParams.get('status') ?? '';
	const query = status ? `?status=${encodeURIComponent(status)}` : '';
	try {
		const response = await gateway<{ listings: Listing[] }>(`/estay/host/listings${query}`, {
			token
		});
		return { listings: (response.listings ?? []).map(withListingArrays), status, error: '' };
	} catch (error) {
		return { listings: [] as Listing[], status, error: describeError(error) };
	}
};
