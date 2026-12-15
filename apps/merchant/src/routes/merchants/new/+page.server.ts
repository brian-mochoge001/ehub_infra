import { fail, redirect } from '@sveltejs/kit';
import type { Actions } from './$types';
import { gateway, GatewayError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { Merchant } from '$lib/merchant-types';

export const actions: Actions = {
	default: async ({ request, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const name = data.get('name')?.toString().trim();
		const description = data.get('description')?.toString().trim();
		const phone_number = data.get('phone_number')?.toString().trim();
		const email = data.get('email')?.toString().trim();
		const address = data.get('address')?.toString().trim();

		if (!name) {
			return fail(400, { error: 'Store name is required' });
		}

		try {
			const res = await gateway<{ merchant: Merchant }>('/merchants', {
				token,
				method: 'POST',
				body: { name, description, phone_number, email, address }
			});
			throw redirect(303, `/merchants/${res.merchant.id}`);
		} catch (error) {
			if (error instanceof Response || (error && typeof error === 'object' && 'status' in error && error.status === 303)) {
				throw error;
			}
			return fail(500, { error: error instanceof GatewayError ? error.message : 'Failed to register merchant' });
		}
	}
};
