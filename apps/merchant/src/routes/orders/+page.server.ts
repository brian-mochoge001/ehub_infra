import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import { resolveQueueView, statusesParam } from '$lib/orders';
import type { Delivery } from '$lib/dispatch-types';

const pageSize = 100;

export const load: PageServerLoad = async ({ locals, cookies, url }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);
	const view = resolveQueueView(url.searchParams.get('view'));

	const params = new URLSearchParams({ limit: String(pageSize) });
	const statuses = statusesParam(view);
	if (statuses) {
		params.set('statuses', statuses);
	}

	try {
		const response = await gateway<{ deliveries?: Delivery[] }>(
			`/dispatch/merchant/deliveries?${params.toString()}`,
			{ token }
		);
		return { deliveries: response.deliveries ?? [], view: view.value, error: '' };
	} catch (error) {
		return {
			deliveries: [] as Delivery[],
			view: view.value,
			error: describeError(error)
		};
	}
};

function text(form: FormData, key: string): string {
	const value = form.get(key);
	return typeof value === 'string' ? value.trim() : '';
}

/** Return to the queue view the form was submitted from. */
function backToQueue(form: FormData): never {
	const view = resolveQueueView(text(form, 'view'));
	redirect(303, view.value === 'pickup' ? '/orders' : `/orders?view=${view.value}`);
}

export const actions: Actions = {
	release: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const deliveryID = text(form, 'delivery_id');
		if (!deliveryID) {
			return fail(400, { message: 'Choose an order before releasing it.' });
		}

		try {
			await gateway(`/dispatch/deliveries/${encodeURIComponent(deliveryID)}/release`, {
				token,
				method: 'POST'
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		backToQueue(form);
	},

	rejectPickup: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const deliveryID = text(form, 'delivery_id');
		const reason = text(form, 'reason');
		if (!deliveryID) {
			return fail(400, { message: 'Choose an order before rejecting its pickup photo.' });
		}

		try {
			await gateway(`/dispatch/deliveries/${encodeURIComponent(deliveryID)}/reject-pickup`, {
				token,
				method: 'POST',
				body: { reason }
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		backToQueue(form);
	},

	ready: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const deliveryID = text(form, 'delivery_id');
		if (!deliveryID) {
			return fail(400, { message: 'Choose an order before marking it packed.' });
		}

		try {
			await gateway(`/dispatch/deliveries/${encodeURIComponent(deliveryID)}/ready`, {
				token,
				method: 'POST'
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		backToQueue(form);
	}
};
