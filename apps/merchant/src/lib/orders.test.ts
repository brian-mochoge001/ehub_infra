import { describe, expect, it } from 'vitest';
import type { Delivery } from './dispatch-types';
import {
	canMarkReady,
	canRelease,
	resolveQueueView,
	serviceLabel,
	statusLabel,
	statusesParam
} from './orders';

function delivery(overrides: Partial<Delivery> = {}): Delivery {
	return { id: 'delivery-1', status: 'picked_up', order_id: 'order-1', ...overrides };
}

describe('queue views', () => {
	it('defaults to the pickup queue for missing or unknown filters', () => {
		expect(resolveQueueView(null).value).toBe('pickup');
		expect(resolveQueueView('nonsense').value).toBe('pickup');
		expect(resolveQueueView('active').value).toBe('active');
	});

	it('sends only valid, case-sensitive statuses to dispatch', () => {
		expect(statusesParam(resolveQueueView(null))).toBe('picked_up');
		expect(statusesParam(resolveQueueView('active'))).toBe(
			'requested,assigned,picked_up,out_for_delivery'
		);
		expect(statusesParam(resolveQueueView('all'))).toBe('');
	});
});

describe('delivery actions', () => {
	it('releases only a picked-up order with a pending pickup photo', () => {
		expect(
			canRelease(
				delivery({
					pickup_proof: {
						id: 'proof-1',
						kind: 'pickup',
						photo_url: 'https://example.test/p.jpg',
						status: 'pending'
					}
				})
			)
		).toBe(true);
		expect(canRelease(delivery())).toBe(false);
		expect(
			canRelease(
				delivery({
					pickup_proof: {
						id: 'proof-1',
						kind: 'pickup',
						photo_url: 'https://example.test/p.jpg',
						status: 'rejected'
					}
				})
			)
		).toBe(false);
		expect(
			canRelease(
				delivery({
					status: 'out_for_delivery',
					pickup_proof: { id: 'proof-1', kind: 'pickup', photo_url: 'https://example.test/p.jpg' }
				})
			)
		).toBe(false);
	});

	it('marks an order packed only while it is requested or assigned and not ready', () => {
		expect(canMarkReady(delivery({ status: 'requested' }))).toBe(true);
		expect(canMarkReady(delivery({ status: 'assigned' }))).toBe(true);
		expect(
			canMarkReady(delivery({ status: 'assigned', vendor_ready_at: '2026-11-12T09:00:00Z' }))
		).toBe(false);
		expect(canMarkReady(delivery({ status: 'picked_up' }))).toBe(false);
	});
});

describe('labels', () => {
	it('humanizes statuses and service keys', () => {
		expect(statusLabel('out_for_delivery')).toBe('out for delivery');
		expect(serviceLabel('food')).toBe('eFood');
		expect(serviceLabel(undefined)).toBe('Delivery');
	});
});
