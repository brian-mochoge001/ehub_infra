import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { listingInputFromForm, requireSession } from '$lib/server/estay';
import type { Listing } from '$lib/estay-types';

export const load: PageServerLoad = ({ locals }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	return {};
};

export const actions: Actions = {
	default: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const input = listingInputFromForm(form);
		try {
			const response = await gateway<{ listing: Listing }>('/estay/host/listings', {
				token,
				method: 'POST',
				body: { input }
			});
			redirect(303, `/listings/${response.listing.id}`);
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
	}
};
