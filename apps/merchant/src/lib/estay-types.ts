export type GatewayUser = {
	id: string;
	roles: string[];
};

export type Amenity = {
	key: string;
	label: string;
	category: string;
};

export type Photo = {
	id: string;
	url: string;
	caption: string;
	sort_order: number;
	is_cover: boolean;
};

export type Listing = {
	id: string;
	host_id: string;
	host_name: string;
	title: string;
	summary: string;
	description: string;
	property_type: string;
	address_line1: string;
	address_line2: string;
	city: string;
	region: string;
	country: string;
	postal_code: string;
	latitude: number;
	longitude: number;
	max_guests: number;
	bedrooms: number;
	beds: number;
	bathrooms: number;
	nightly_price: number;
	cleaning_fee: number;
	currency: string;
	min_nights: number;
	max_nights: number;
	instant_book: boolean;
	status: 'draft' | 'published' | 'paused' | 'archived' | string;
	rating: number;
	review_count: number;
	created_at: string;
	updated_at: string;
	amenities: Amenity[];
	photos: Photo[];
};

export type HostProfile = {
	user_id: string;
	display_name: string;
	bio: string;
	merchant_id: string;
	created_at: string;
	updated_at: string;
};

export type CalendarBlock = {
	id: string;
	start_date: string;
	end_date: string;
	kind: 'blocked' | 'booked' | string;
	note: string;
};

export type Booking = {
	id: string;
	listing_id: string;
	listing_title: string;
	city: string;
	host_id: string;
	host_name: string;
	guest_user_id: string;
	check_in: string;
	check_out: string;
	guests: number;
	nights: number;
	nightly_price: number;
	subtotal: number;
	cleaning_fee: number;
	service_fee: number;
	total_amount: number;
	currency: string;
	status: 'pending' | 'confirmed' | 'declined' | 'cancelled' | 'completed' | string;
	guest_note: string;
	host_note: string;
	created_at: string;
	updated_at: string;
};

export type ListingInput = {
	title: string;
	summary: string;
	description: string;
	property_type: string;
	address_line1: string;
	address_line2: string;
	city: string;
	region: string;
	country: string;
	postal_code: string;
	latitude: number;
	longitude: number;
	max_guests: number;
	bedrooms: number;
	beds: number;
	bathrooms: number;
	nightly_price: number;
	cleaning_fee: number;
	min_nights: number;
	max_nights: number;
	instant_book: boolean;
};
