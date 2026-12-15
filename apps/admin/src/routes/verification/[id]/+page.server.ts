import { error, fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { GatewayError, describeError, gateway } from '$lib/server/gateway';
import { requireAdmin } from '$lib/server/auth';
import type { VerificationReview } from '$lib/types';

function failureStatus(error: unknown): number {
	if (error instanceof GatewayError && error.status >= 400 && error.status < 500) {
		return error.status;
	}
	return 500;
}

export const load: PageServerLoad = async ({ params, locals, cookies }) => {
	const token = requireAdmin(locals, cookies);
	try {
		const review = await gateway<VerificationReview>(`/admin/verification/${params.id}`, { token });
		return { review };
	} catch (err) {
		if (err instanceof GatewayError && err.status === 404) {
			error(404, 'Merchant not found');
		}
		error(500, err instanceof GatewayError ? err.message : 'Failed to load verification review');
	}
};

export const actions: Actions = {
	reviewDocument: async ({ request, params, locals, cookies }) => {
		const token = requireAdmin(locals, cookies);
		const form = await request.formData();
		const documentId = String(form.get('document_id') ?? '').trim();
		const status = String(form.get('status') ?? '').trim();
		const notes = String(form.get('notes') ?? '').trim();
		if (!documentId || !status) {
			return fail(400, { error: 'Choose a document decision.' });
		}
		try {
			await gateway(`/admin/verification/${params.id}/documents/${documentId}/review`, {
				token,
				method: 'POST',
				body: { status, notes }
			});
			return { success: true, message: 'Document decision saved.' };
		} catch (err) {
			return fail(failureStatus(err), { error: describeError(err) });
		}
	},

	updateStatus: async ({ request, params, locals, cookies }) => {
		const token = requireAdmin(locals, cookies);
		const form = await request.formData();
		const status = String(form.get('status') ?? '').trim();
		const reason = String(form.get('reason') ?? '').trim();
		if (!status) {
			return fail(400, { error: 'Choose a verification status.' });
		}
		try {
			await gateway(`/merchants/${params.id}/status`, {
				token,
				method: 'PUT',
				body: { status, reason }
			});
			return { success: true, message: 'Merchant verification status updated.' };
		} catch (err) {
			return fail(failureStatus(err), { error: describeError(err) });
		}
	},

	updateCapability: async ({ request, params, locals, cookies }) => {
		const token = requireAdmin(locals, cookies);
		const form = await request.formData();
		const service = String(form.get('service_type') ?? '').trim();
		const status = String(form.get('status') ?? '').trim();
		const reason = String(form.get('reason') ?? '').trim();
		if (!service || !status) {
			return fail(400, { error: 'Choose a capability status.' });
		}
		try {
			await gateway(`/merchants/${params.id}/capabilities/${encodeURIComponent(service)}/status`, {
				token,
				method: 'PUT',
				body: { status, reason }
			});
			return { success: true, message: 'Capability status updated.' };
		} catch (err) {
			return fail(failureStatus(err), { error: describeError(err) });
		}
	}
};
