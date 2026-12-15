import { error, fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import { gateway, describeError, GatewayError } from '$lib/server/gateway';
import {
	listingInputFromForm,
	requireSession,
	selectedAmenities,
	withListingArrays
} from '$lib/server/estay';
import { addDaysISO, todayISO } from '$lib/format';
import type { Amenity, Booking, CalendarBlock, Listing } from '$lib/estay-types';

async function loadListing(token: string, id: string): Promise<Listing> {
	const response = await gateway<{ listing: Listing }>(`/estay/host/listings/${id}`, { token });
	return response.listing;
}

export const load: PageServerLoad = async ({ locals, cookies, params }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);
	const from = todayISO();
	const to = addDaysISO(180);
	try {
		const [listing, amenities, calendar] = await Promise.all([
			loadListing(token, params.id),
			gateway<{ amenities: Amenity[] }>('/estay/amenities'),
			gateway<{ blocks: CalendarBlock[]; bookings: Booking[] }>(
				`/estay/host/listings/${params.id}/calendar?from=${from}&to=${to}`,
				{ token }
			)
		]);
		return {
			listing: withListingArrays(listing),
			amenities: amenities.amenities ?? [],
			blocks: calendar.blocks ?? [],
			calendarBookings: calendar.bookings ?? [],
			from,
			to,
			error: ''
		};
	} catch (cause) {
		if (cause instanceof GatewayError && cause.status === 404) {
			error(404, 'Listing not found');
		}
		error(502, describeError(cause));
	}
};

function listingPath(id: string): string {
	return `/listings/${id}`;
}

export const actions: Actions = {
	save: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const input = listingInputFromForm(await request.formData());
		try {
			await gateway(`/estay/host/listings/${params.id}`, {
				token,
				method: 'PUT',
				body: { input }
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	status: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const status = String(form.get('status') ?? '');
		try {
			await gateway(`/estay/host/listings/${params.id}/status`, {
				token,
				method: 'POST',
				body: { status }
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	amenities: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const keys = selectedAmenities(await request.formData());
		try {
			await gateway(`/estay/host/listings/${params.id}/amenities`, {
				token,
				method: 'PUT',
				body: { amenity_keys: keys }
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	addPhoto: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		try {
			await gateway(`/estay/host/listings/${params.id}/photos`, {
				token,
				method: 'POST',
				body: {
					url: String(form.get('url') ?? ''),
					caption: String(form.get('caption') ?? ''),
					is_cover: form.get('is_cover') === 'on'
				}
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	deletePhoto: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const photoID = String(form.get('photo_id') ?? '');
		try {
			await gateway(`/estay/host/listings/${params.id}/photos/${photoID}`, {
				token,
				method: 'DELETE'
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	setCover: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const photoID = String(form.get('photo_id') ?? '');
		try {
			await gateway(`/estay/host/listings/${params.id}/cover`, {
				token,
				method: 'POST',
				body: { photo_id: photoID }
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	addBlock: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		try {
			await gateway(`/estay/host/listings/${params.id}/blocks`, {
				token,
				method: 'POST',
				body: {
					start_date: String(form.get('start_date') ?? ''),
					end_date: String(form.get('end_date') ?? ''),
					note: String(form.get('note') ?? '')
				}
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	},

	deleteBlock: async ({ locals, cookies, params, request }) => {
		if (!locals.user) {
			redirect(303, '/login');
		}
		const token = requireSession(cookies);
		const form = await request.formData();
		const blockID = String(form.get('block_id') ?? '');
		try {
			await gateway(`/estay/host/listings/${params.id}/blocks/${blockID}`, {
				token,
				method: 'DELETE'
			});
		} catch (cause) {
			return fail(400, { message: describeError(cause) });
		}
		redirect(303, listingPath(params.id));
	}
};
