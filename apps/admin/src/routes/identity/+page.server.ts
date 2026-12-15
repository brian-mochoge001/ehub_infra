import type { PageServerLoad } from './$types';
import { describeError, gateway } from '$lib/server/gateway';
import { requireAdmin } from '$lib/server/auth';
import type { IdentityQueue } from '$lib/types';

const pageSize = 25;

export const load: PageServerLoad = async ({ locals, cookies, url }) => {
	const token = requireAdmin(locals, cookies);
	const status = url.searchParams.get('status')?.trim() ?? '';
	const page = Math.max(1, Number.parseInt(url.searchParams.get('page') ?? '1', 10) || 1);
	const params = new URLSearchParams();
	if (status) params.set('status', status);
	params.set('limit', String(pageSize));
	params.set('offset', String((page - 1) * pageSize));

	try {
		const queue = await gateway<IdentityQueue>(`/admin/identity/queue?${params.toString()}`, {
			token
		});
		return {
			queue,
			status,
			page,
			pageSize,
			error: ''
		};
	} catch (error) {
		return {
			queue: { verifications: [] } as IdentityQueue,
			status,
			page,
			pageSize,
			error: describeError(error)
		};
	}
};
