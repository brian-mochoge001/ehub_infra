import type { Delivery, DeliveryStatus } from './dispatch-types';

/**
 * The queue filters the merchant dashboard sends to
 * `GET /dispatch/merchant/deliveries`. Status matching is exact and
 * case-sensitive in dispatch, so every value here comes from the shared union.
 */
export type QueueViewValue = 'pickup' | 'active' | 'delivered' | 'cancelled' | 'all';

export type QueueView = {
	value: QueueViewValue;
	label: string;
	statuses: DeliveryStatus[];
	empty: string;
};

export const queueViews: QueueView[] = [
	{
		value: 'pickup',
		label: 'Pickup queue',
		statuses: ['picked_up'],
		empty:
			'No orders are waiting for release. When a courier uploads a pickup photo, the order appears here.'
	},
	{
		value: 'active',
		label: 'In progress',
		statuses: ['requested', 'assigned', 'picked_up', 'out_for_delivery'],
		empty: 'No deliveries are in progress right now.'
	},
	{
		value: 'delivered',
		label: 'Delivered',
		statuses: ['delivered', 'completed'],
		empty: 'No delivered orders in this view yet.'
	},
	{
		value: 'cancelled',
		label: 'Cancelled',
		statuses: ['cancelled'],
		empty: 'No cancelled deliveries in this view.'
	},
	{
		value: 'all',
		label: 'All',
		statuses: [],
		empty: 'No deliveries found for the stores you manage.'
	}
];

/** Unknown or missing filters fall back to the pickup queue. */
export function resolveQueueView(value: string | null | undefined): QueueView {
	return queueViews.find((view) => view.value === value) ?? queueViews[0];
}

/** An empty string means "every status" to the gateway. */
export function statusesParam(view: QueueView): string {
	return view.statuses.join(',');
}

/**
 * A `picked_up` delivery can be released while its latest pickup photo is
 * pending. A rejected photo must be retaken, and a delivery without a photo
 * cannot be verified yet.
 */
export function canRelease(delivery: Delivery): boolean {
	const proof = delivery.pickup_proof;
	return (
		delivery.status === 'picked_up' && Boolean(proof?.photo_url) && proof?.status !== 'rejected'
	);
}

/** The merchant can mark a requested or assigned order packed exactly once. */
export function canMarkReady(delivery: Delivery): boolean {
	return (
		(delivery.status === 'requested' || delivery.status === 'assigned') && !delivery.vendor_ready_at
	);
}

export function statusLabel(status: string): string {
	return status.replaceAll('_', ' ');
}

export function serviceLabel(service: string | undefined): string {
	switch (service) {
		case 'food':
			return 'eFood';
		case 'grocery':
			return 'eGrocery';
		case 'liquor':
			return 'eLiquor';
		default:
			return service || 'Delivery';
	}
}
