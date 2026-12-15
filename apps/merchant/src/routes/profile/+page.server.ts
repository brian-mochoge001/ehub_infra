import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { HostProfile } from '$lib/estay-types';
import type { Capability, Merchant } from '$lib/merchant-types';

export const load: PageServerLoad = async ({ locals, cookies }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);
	try {
		const [profileResponse, merchantsResponse] = await Promise.all([
			gateway<{ profile: HostProfile }>('/estay/host/profile', { token }),
			gateway<{ merchants: Merchant[] }>('/merchants/me', { token })
		]);
		const profile = profileResponse.profile;
		let capabilities: Capability[] = [];
		if (profile?.merchant_id) {
			try {
				const caps = await gateway<{ capabilities: Capability[] }>(
					`/merchants/${profile.merchant_id}/capabilities`,
					{ token }
				);
				capabilities = caps.capabilities ?? [];
			} catch {
				// The store link may be stale. The profile still renders; publish
				// will re-check the live merchant state.
			}
		}
		return {
			profile,
			merchants: merchantsResponse.merchants ?? [],
			capabilities,
			error: ''
		};
	} catch (error) {
		return { profile: null, merchants: [] as Merchant[], capabilities: [] as Capability[], error: describeError(error) };
	}
};

export const actions: Actions = {
	default: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		try {
			await gateway('/estay/host/profile', {
				token,
				method: 'PUT',
				body: {
					display_name: String(form.get('display_name') ?? ''),
					bio: String(form.get('bio') ?? '')
				}
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		redirect(303, '/profile');
	},

	linkMerchant: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const merchantID = String(form.get('merchant_id') ?? '').trim();
		try {
			await gateway('/estay/host/merchant', {
				token,
				method: 'PUT',
				body: { merchant_id: merchantID }
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		redirect(303, '/profile');
	}
};
