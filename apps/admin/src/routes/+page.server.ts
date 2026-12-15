import type { PageServerLoad } from './$types';
import { describeError, gateway } from '$lib/server/gateway';
import { requireAdmin } from '$lib/server/auth';
import type { VerificationQueue } from '$lib/types';

const statuses = ['pending', 'under_review', 'documents_requested', 'document_verified', 'rejected'];

export const load: PageServerLoad = async ({ locals, cookies }) => {
	const token = requireAdmin(locals, cookies);
	try {
		const queue = await gateway<VerificationQueue>('/admin/verification/queue?limit=100', { token });
		const counts: Record<string, number> = {};
		for (const status of statuses) counts[status] = 0;
		for (const item of queue.items) {
			counts[item.merchant.verification_status] = (counts[item.merchant.verification_status] ?? 0) + 1;
		}
		return { queue, counts, statuses, error: '' };
	} catch (error) {
		return {
			queue: { items: [], total: 0 } as VerificationQueue,
			counts: Object.fromEntries(statuses.map((status) => [status, 0])),
			statuses,
			error: describeError(error)
		};
	}
};
