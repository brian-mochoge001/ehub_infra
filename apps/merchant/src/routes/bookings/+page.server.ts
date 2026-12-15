import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession } from '$lib/server/estay';
import type { Booking } from '$lib/estay-types';

export const load: PageServerLoad = async ({ locals, cookies, url }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);
	const status = url.searchParams.get('status') ?? '';
	const query = status ? `?status=${encodeURIComponent(status)}&limit=100` : '?limit=100';
	try {
		const response = await gateway<{ bookings: Booking[] }>(`/estay/host/bookings${query}`, {
			token
		});
		return { bookings: response.bookings ?? [], status, error: '' };
	} catch (error) {
		return { bookings: [] as Booking[], status, error: describeError(error) };
	}
};

export const actions: Actions = {
	confirm: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const bookingID = String((await request.formData()).get('booking_id') ?? '');
		try {
			await gateway(`/estay/host/bookings/${bookingID}/confirm`, { token, method: 'POST' });
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		redirect(303, '/bookings');
	},

	decline: async ({ locals, cookies, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const bookingID = String(form.get('booking_id') ?? '');
		const reason = String(form.get('reason') ?? '');
		try {
			await gateway(`/estay/host/bookings/${bookingID}/decline`, {
				token,
				method: 'POST',
				body: { reason }
			});
		} catch (error) {
			return fail(400, { message: describeError(error) });
		}
		redirect(303, '/bookings');
	}
};
