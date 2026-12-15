import { fail, error } from '@sveltejs/kit';
import type { PageServerLoad, Actions } from './$types';
import { gateway, GatewayError, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { Capability, ManagedMerchant, MerchantDocument, MerchantStaff, StaffRole, StaffStatus } from '$lib/merchant-types';

const staffRoles: StaffRole[] = ['manager', 'cashier', 'delivery'];
const staffStatuses: StaffStatus[] = ['active', 'suspended'];

export const load: PageServerLoad = async ({ params, cookies, locals, url }) => {
	const token = requireSession(cookies);
	try {
		const managed = await gateway<ManagedMerchant>(`/merchants/${params.id}/manage`, { token });
		const isOwner = managed.is_owner || managed.merchant.owner_id === locals.user?.id;

		const [capsRes, documentsRes, staffRes] = await Promise.all([
			gateway<{ capabilities: Capability[] }>(`/merchants/${params.id}/capabilities`, { token }),
			isOwner
				? gateway<{ documents: MerchantDocument[] }>(`/merchants/${params.id}/documents`, { token })
				: Promise.resolve({ documents: [] as MerchantDocument[] }),
			isOwner
				? gateway<{ staff: MerchantStaff[] }>(`/merchants/${params.id}/staff`, { token })
				: Promise.resolve({ staff: [] as MerchantStaff[] })
		]);

		return {
			merchant: managed.merchant,
			capabilities: capsRes.capabilities ?? [],
			documents: documentsRes.documents ?? [],
			staff: staffRes.staff ?? [],
			accessRole: managed.access_role ?? (isOwner ? 'owner' : 'staff'),
			isOwner,
			permissions: managed.permissions ?? [],
			origin: url.origin,
			error: ''
		};
	} catch (err) {
		if (err instanceof GatewayError && err.status === 404) {
			throw error(404, 'Merchant store not found');
		}
		throw error(500, err instanceof GatewayError ? err.message : 'Failed to load merchant details');
	}
};

export const actions: Actions = {
	enroll: async ({ request, params, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const service_type = data.get('service_type')?.toString().trim();

		if (!service_type) {
			return fail(400, { error: 'Service type is required' });
		}

		try {
			await gateway(`/merchants/${params.id}/capabilities`, {
				token,
				method: 'POST',
				body: { service_type }
			});
			return { success: true, message: 'Capability enrolled. An administrator must approve it.' };
		} catch (err) {
			return fail(500, { error: err instanceof GatewayError ? err.message : 'Failed to enroll capability' });
		}
	},

	uploadDocument: async ({ request, params, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const type = data.get('type')?.toString().trim();
		const url = data.get('url')?.toString().trim();
		if (!type || !url) {
			return fail(400, { error: 'Choose a document type and provide the document URL.' });
		}
		try {
			await gateway(`/merchants/${params.id}/documents`, {
				token,
				method: 'POST',
				body: { type, url }
			});
			return { success: true, message: 'Document added. Submit the store for review when ready.' };
		} catch (err) {
			return fail(400, { error: describeError(err) });
		}
	},

	submitVerification: async ({ params, cookies }) => {
		const token = requireSession(cookies);
		try {
			await gateway(`/merchants/${params.id}/verification/submit`, {
				token,
				method: 'POST'
			});
			return { success: true, message: 'Store submitted for verification review.' };
		} catch (err) {
			return fail(412, { error: describeError(err) });
		}
	},

	inviteStaff: async ({ request, params, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const user_id = data.get('user_id')?.toString().trim();
		const role = data.get('role')?.toString().trim() as StaffRole;
		if (!user_id) {
			return fail(400, { error: 'An eHub user id is required.' });
		}
		if (!staffRoles.includes(role)) {
			return fail(400, { error: 'Choose a valid store role.' });
		}
		try {
			const result = await gateway<{ staff: MerchantStaff }>(`/merchants/${params.id}/staff`, {
				token,
				method: 'POST',
				body: { user_id, role }
			});
			return {
				success: true,
				message: `Invitation created for ${user_id}.`,
				invitation_token: result.staff.invitation_token ?? '',
				invited_user_id: user_id
			};
		} catch (err) {
			return fail(err instanceof GatewayError && err.status === 409 ? 409 : 400, {
				error: describeError(err)
			});
		}
	},

	updateStaff: async ({ request, params, cookies }) => {
		const token = requireSession(cookies);
		const data = await request.formData();
		const staff_id = data.get('staff_id')?.toString().trim();
		const role = data.get('role')?.toString().trim() as StaffRole;
		const status = data.get('status')?.toString().trim() as StaffStatus;
		if (!staff_id) {
			return fail(400, { error: 'Staff member is required.' });
		}
		if (!staffRoles.includes(role)) {
			return fail(400, { error: 'Choose a valid store role.' });
		}
		if (!staffStatuses.includes(status)) {
			return fail(400, { error: 'Choose a valid staff status.' });
		}
		try {
			await gateway(`/merchants/${params.id}/staff/${staff_id}`, {
				token,
				method: 'PUT',
				body: { role, status }
			});
			return { success: true, message: 'Staff member updated.' };
		} catch (err) {
			return fail(400, { error: describeError(err) });
		}
	}
};
