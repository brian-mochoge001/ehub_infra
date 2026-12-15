import { error, fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { GatewayError, describeError, gateway } from '$lib/server/gateway';
import { requireAdmin } from '$lib/server/auth';
import type { IdentityVerificationDetail } from '$lib/types';

function failureStatus(err: unknown): number {
	if (err instanceof GatewayError && err.status >= 400 && err.status < 500) {
		return err.status;
	}
	return 500;
}

export const load: PageServerLoad = async ({ params, locals, cookies }) => {
	const token = requireAdmin(locals, cookies);
	try {
		const detail = await gateway<IdentityVerificationDetail>(
			`/admin/identity/verifications/${encodeURIComponent(params.id)}`,
			{ token }
		);
		return { detail };
	} catch (err) {
		if (err instanceof GatewayError && err.status === 404) {
			error(404, 'Identity submission not found');
		}
		error(500, err instanceof GatewayError ? err.message : 'Failed to load identity submission');
	}
};

export const actions: Actions = {
	review: async ({ request, params, locals, cookies }) => {
		const token = requireAdmin(locals, cookies);
		const form = await request.formData();
		const decision = String(form.get('decision') ?? '').trim();
		const fullName = String(form.get('full_name') ?? '').trim();
		const documentNumber = String(form.get('document_number') ?? '').trim();
		const dateOfBirth = String(form.get('date_of_birth') ?? '').trim();
		const idExpiryDate = String(form.get('id_expiry_date') ?? '').trim();
		const rejectionReason = String(form.get('rejection_reason') ?? '').trim();
		const reviewNote = String(form.get('review_note') ?? '').trim();

		if (decision !== 'approved' && decision !== 'rejected') {
			return fail(400, { error: 'Choose approve or reject.' });
		}
		if (decision === 'approved') {
			if (!fullName || !documentNumber || !dateOfBirth) {
				return fail(400, {
					error:
						'Approval requires the full name, document number and date of birth read from the evidence. Add the ID expiry date only when the document prints one.'
				});
			}
		}
		if (decision === 'rejected' && !rejectionReason) {
			return fail(400, { error: 'Record a rejection reason for the audit trail.' });
		}

		try {
			await gateway(`/admin/identity/verifications/${encodeURIComponent(params.id)}/review`, {
				token,
				method: 'POST',
				body: {
					decision,
					fullName,
					documentNumber,
					dateOfBirth,
					idExpiryDate,
					rejectionReason,
					reviewNote
				}
			});
			return {
				success: true,
				message:
					decision === 'approved'
						? 'Identity approved. The evidence images are being deleted and the document number is stored only as a one-way hash.'
						: 'Identity rejected. The evidence images are being deleted.'
			};
		} catch (err) {
			return fail(failureStatus(err), { error: describeError(err) });
		}
	}
};
