import type { PageServerLoad } from './$types';
import { describeError, gateway } from '$lib/server/gateway';
import { requireAdmin } from '$lib/server/auth';
import type { VerificationQueue } from '$lib/types';

const pageSize = 25;

export const load: PageServerLoad = async ({ locals, cookies, url }) => {
	const token = requireAdmin(locals, cookies);
	const status = url.searchParams.get('status')?.trim() ?? '';
	const q = url.searchParams.get('q')?.trim() ?? '';
	const page = Math.max(1, Number.parseInt(url.searchParams.get('page') ?? '1', 10) || 1);
	const params = new URLSearchParams();
	if (status) params.set('status', status);
	if (q) params.set('q', q);
	params.set('limit', String(pageSize));
	params.set('offset', String((page - 1) * pageSize));

	try {
		const queue = await gateway<VerificationQueue>(`/admin/verification/queue?${params.toString()}`, {
			token
		});
		return { queue, status, q, page, pageSize, error: '' };
	} catch (error) {
		return {
			queue: { items: [], total: 0 } as VerificationQueue,
			status,
			q,
			page,
			pageSize,
			error: describeError(error)
		};
	}
};
