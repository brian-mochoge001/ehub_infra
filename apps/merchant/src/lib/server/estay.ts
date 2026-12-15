import { redirect } from '@sveltejs/kit';
import type { Cookies } from '@sveltejs/kit';
import type { Listing, ListingInput } from '$lib/estay-types';
import { SESSION_COOKIE } from './session';

export function sessionToken(cookies: Cookies): string | null {
	return cookies.get(SESSION_COOKIE) ?? null;
}

export function requireSession(cookies: Cookies): string {
	const token = sessionToken(cookies);
	if (!token) {
		redirect(303, '/login');
	}
	return token;
}

function text(form: FormData, key: string): string {
	const value = form.get(key);
	return typeof value === 'string' ? value.trim() : '';
}

function number(form: FormData, key: string, fallback = 0): number {
	const value = Number.parseFloat(text(form, key));
	return Number.isFinite(value) ? value : fallback;
}

function integer(form: FormData, key: string, fallback = 0): number {
	const value = Number.parseInt(text(form, key), 10);
	return Number.isFinite(value) ? value : fallback;
}

function checked(form: FormData, key: string): boolean {
	const value = form.get(key);
	return value === 'on' || value === 'true' || value === '1';
}

/**
 * One parser for both create and edit so a field cannot be accepted by one form
 * and silently dropped by the other. Validation stays in estay-service; this
 * only shapes the payload.
 */
export function listingInputFromForm(form: FormData): ListingInput {
	let maxNights = integer(form, 'max_nights', 365);
	if (maxNights < 1) {
		maxNights = 365;
	}
	return {
		title: text(form, 'title'),
		summary: text(form, 'summary'),
		description: text(form, 'description'),
		property_type: text(form, 'property_type') || 'apartment',
		address_line1: text(form, 'address_line1'),
		address_line2: text(form, 'address_line2'),
		city: text(form, 'city'),
		region: text(form, 'region'),
		country: text(form, 'country') || 'Kenya',
		postal_code: text(form, 'postal_code'),
		latitude: number(form, 'latitude'),
		longitude: number(form, 'longitude'),
		max_guests: integer(form, 'max_guests', 1),
		bedrooms: integer(form, 'bedrooms', 1),
		beds: integer(form, 'beds', 1),
		bathrooms: number(form, 'bathrooms', 1),
		nightly_price: number(form, 'nightly_price'),
		cleaning_fee: number(form, 'cleaning_fee'),
		min_nights: integer(form, 'min_nights', 1),
		max_nights: maxNights,
		instant_book: checked(form, 'instant_book')
	};
}

export function selectedAmenities(form: FormData): string[] {
	return form
		.getAll('amenities')
		.map((value) => (typeof value === 'string' ? value.trim() : ''))
		.filter(Boolean);
}

/**
 * protojson omits empty repeated fields, so a listing without photos or
 * amenities arrives with those keys missing. Normalise once at the boundary so
 * every page and component can assume arrays.
 */
export function withListingArrays(listing: Listing): Listing {
	return {
		...listing,
		photos: listing.photos ?? [],
		amenities: listing.amenities ?? []
	};
}
