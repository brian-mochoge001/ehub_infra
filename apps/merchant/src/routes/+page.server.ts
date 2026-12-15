import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';
import { gateway, describeError } from '$lib/server/gateway';
import { requireSession, withListingArrays } from '$lib/server/estay';
import { todayISO } from '$lib/format';
import type { HostProfile, Listing, Booking } from '$lib/estay-types';

export const load: PageServerLoad = async ({ locals, cookies }) => {
	if (!locals.user) {
		redirect(303, '/login');
	}
	const token = requireSession(cookies);

	try {
		const [profileResponse, listingsResponse, bookingsResponse] = await Promise.all([
			gateway<{ profile: HostProfile }>('/estay/host/profile', { token }),
			gateway<{ listings: Listing[] }>('/estay/host/listings', { token }),
			gateway<{ bookings: Booking[] }>('/estay/host/bookings?limit=100', { token })
		]);
		const today = todayISO();
		const listings = (listingsResponse.listings ?? []).map(withListingArrays);
		const bookings = bookingsResponse.bookings ?? [];
		return {
			profile: profileResponse.profile,
			listings,
			pending: bookings.filter((booking) => booking.status === 'pending'),
			upcoming: bookings.filter(
				(booking) =>
					(booking.status === 'confirmed' || booking.status === 'pending') &&
					booking.check_out >= today
			),
			error: ''
		};
	} catch (error) {
		return {
			profile: null,
			listings: [] as Listing[],
			pending: [] as Booking[],
			upcoming: [] as Booking[],
			error: describeError(error)
		};
	}
};
