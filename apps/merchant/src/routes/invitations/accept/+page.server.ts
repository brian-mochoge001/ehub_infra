import { fail } from '@sveltejs/kit';
import type { PageServerLoad, Actions } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { MerchantStaff } from '$lib/merchant-types';

export const load: PageServerLoad = async ({ url, cookies }) => {
	requireSession(cookies);
	return {
		token: url.searchParams.get('token') ?? '',
		error: '',
		success: false,
		merchantId: ''
	};
};

export const actions: Actions = {
	accept: async ({ request, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const raw = data.get('token')?.toString().trim() ?? '';
		let invitation = raw;
		if (raw.includes('/invitations/accept')) {
			try {
				const parsed = new URL(raw, 'http://localhost');
				invitation = parsed.searchParams.get('token') ?? raw;
			} catch {
				invitation = raw;
			}
		}
		if (!invitation) {
			return fail(400, { error: 'Paste the invitation token from the store owner.' });
		}
		try {
			const result = await gateway<{ staff: MerchantStaff }>('/staff/invitations/accept', {
				token,
				method: 'POST',
				body: { token: invitation }
			});
			return {
				success: true,
				error: '',
				merchantId: result.staff.merchant_id
			};
		} catch (err) {
			return fail(400, { error: describeError(err), success: false, merchantId: '' });
		}
	}
};
