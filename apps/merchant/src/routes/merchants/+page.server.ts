import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { Merchant } from '$lib/merchant-types';

export const load: PageServerLoad = async ({ cookies }) => {
	const token = requireSession(cookies);
	try {
		const res = await gateway<{ merchants: Merchant[] }>('/merchants/me', { token });
		return {
			merchants: res.merchants ?? [],
			error: ''
		};
	} catch (error) {
		return {
			merchants: [] as Merchant[],
			error: describeError(error)
		};
	}
};
