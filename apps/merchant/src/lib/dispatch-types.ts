/**
 * Shapes returned by the gateway's dispatch endpoints. The gateway serializes
 * proto messages with proto field names and omits empty fields, so most values
 * are optional and every list may be absent.
 */
export type GeoPoint = {
	latitude: number;
	longitude: number;
};

export type DeliveryProof = {
	id: string;
	/** pickup | dropoff */
	kind: string;
	photo_url: string;
	taken_by?: string;
	taken_at?: string;
	/** pending | verified | rejected */
	status?: string;
	verified_by?: string;
	verified_at?: string;
	rejection_reason?: string;
	notes?: string;
};

export type DeliveryStatus =
	| 'requested'
	| 'assigned'
	| 'picked_up'
	| 'out_for_delivery'
	| 'delivered'
	| 'completed'
	| 'cancelled';

/**
 * One courier task for a vendor sub-order. `merchant_id` is the dispatch
 * business id, not the merchant-service store id.
 */
export type Delivery = {
	id: string;
	status: DeliveryStatus | string;
	/** The vendor sub-order this delivery fulfils. */
	order_id: string;
	/** The checkout group the sub-order belongs to. */
	parent_order_id?: string;
	/** food | grocery | liquor */
	service?: string;
	merchant_name?: string;
	merchant_id?: string;
	/** The courier's user id; absent until a courier accepts. */
	driver_id?: string;
	driver_name?: string;
	vehicle_type?: string;
	cargo_weight_kg?: number;
	/** Decimal amounts are serialized as strings. */
	total_amount?: string;
	currency?: string;
	fare_amount?: string;
	fare_currency?: string;
	distance_km?: number;
	duration_minutes?: number;
	pickup_location?: GeoPoint;
	dropoff_location?: GeoPoint;
	distance_meters?: number;
	created_at?: string;
	accepted_at?: string;
	picked_up_at?: string;
	out_for_delivery_at?: string;
	delivered_at?: string;
	completed_at?: string;
	customer_confirmed_at?: string;
	cancelled_at?: string;
	/** When the merchant marked the basket packed; pickup is refused before it. */
	vendor_ready_at?: string;
	expires_at?: string;
	released_by?: string;
	/** The latest pickup photo, which the cashier verifies before release. */
	pickup_proof?: DeliveryProof;
	/** The latest dropoff photo. */
	dropoff_proof?: DeliveryProof;
};
