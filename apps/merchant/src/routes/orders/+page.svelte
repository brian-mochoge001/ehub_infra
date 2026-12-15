<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { formatAmount, formatDateTime, statusTone } from '$lib/format';
	import {
		canMarkReady,
		canRelease,
		queueViews,
		resolveQueueView,
		serviceLabel,
		statusLabel
	} from '$lib/orders';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	const pollMs = 10_000;
	let refreshing = $state(false);
	let lastUpdated = $state('');

	const view = $derived(resolveQueueView(data.view));

	async function refresh() {
		if (refreshing) {
			return;
		}
		refreshing = true;
		try {
			await invalidateAll();
			lastUpdated = new Date().toLocaleTimeString('en-KE', {
				hour: '2-digit',
				minute: '2-digit',
				second: '2-digit',
				hour12: false
			});
		} finally {
			refreshing = false;
		}
	}

	$effect(() => {
		const timer = setInterval(() => {
			if (!document.hidden) {
				refresh().catch(() => undefined);
			}
		}, pollMs);

		const onVisibilityChange = () => {
			if (!document.hidden) {
				refresh().catch(() => undefined);
			}
		};
		document.addEventListener('visibilitychange', onVisibilityChange);

		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', onVisibilityChange);
		};
	});
</script>

<svelte:head><title>Order queue · eHub Merchant</title></svelte:head>

<div class="mb-6 flex flex-wrap items-start justify-between gap-4">
	<div>
		<h1 class="text-2xl font-semibold tracking-tight text-slate-900">Order queue</h1>
		<p class="mt-1 text-sm text-slate-600">
			Check the courier's pickup photo, release an order, and follow every delivery for the stores
			you manage.
		</p>
	</div>
	<button
		type="button"
		onclick={() => void refresh()}
		disabled={refreshing}
		class="rounded-lg border border-slate-300 bg-white px-4 py-2.5 text-sm font-semibold text-slate-700 shadow-sm hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
	>
		{refreshing ? 'Refreshing…' : 'Refresh now'}
	</button>
</div>

<p class="mb-5 text-xs text-slate-500">
	{lastUpdated ? `Last refreshed at ${lastUpdated}.` : 'Auto-refresh every 10 seconds.'}
	Order times are UTC.
</p>

{#if form?.message}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{form.message}
	</div>
{/if}

{#if data.error}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<nav class="mb-5 flex flex-wrap gap-2" aria-label="Order queue views">
	{#each queueViews as option (option.value)}
		<a
			href={option.value === 'pickup' ? '/orders' : `/orders?view=${option.value}`}
			aria-current={data.view === option.value ? 'page' : undefined}
			class="rounded-full px-3 py-1.5 text-sm font-medium {data.view === option.value
				? 'bg-slate-900 text-white'
				: 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}"
		>
			{option.label}
		</a>
	{/each}
</nav>

{#if data.deliveries.length === 0}
	<div class="rounded-xl border border-dashed border-slate-300 bg-white px-6 py-16 text-center">
		<h2 class="text-lg font-semibold text-slate-900">Nothing in {view.label.toLowerCase()}</h2>
		<p class="mt-2 text-sm text-slate-600">{view.empty}</p>
	</div>
{:else}
	<p class="mb-3 text-sm text-slate-500">
		{data.deliveries.length} order{data.deliveries.length === 1 ? '' : 's'} in {view.label.toLowerCase()}.
	</p>
	<div class="space-y-4">
		{#each data.deliveries as delivery (delivery.id)}
			{@const release = canRelease(delivery)}
			{@const ready = canMarkReady(delivery)}
			<article class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
				<div class="flex flex-wrap items-start justify-between gap-4">
					<div class="min-w-0">
						<div class="flex flex-wrap items-center gap-2">
							<h2 class="font-semibold text-slate-900">{delivery.merchant_name || 'Store'}</h2>
							<span class="rounded-full bg-rose-50 px-2.5 py-1 text-xs font-medium text-rose-700">
								{serviceLabel(delivery.service)}
							</span>
							<span
								class="rounded-full px-2.5 py-1 text-xs font-medium {statusTone(delivery.status)}"
							>
								{statusLabel(delivery.status)}
							</span>
						</div>
						<p class="mt-2 font-mono text-xs text-slate-500" title={delivery.order_id}>
							Order {delivery.order_id}
						</p>
					</div>
					<div class="text-right">
						<p class="text-lg font-semibold text-slate-900">
							{formatAmount(delivery.total_amount, delivery.currency)}
						</p>
						<p class="text-xs text-slate-500">Order total</p>
						{#if delivery.fare_amount}
							<p class="mt-1 text-xs text-slate-500">
								Courier {formatAmount(
									delivery.fare_amount,
									delivery.fare_currency || delivery.currency
								)}
							</p>
						{/if}
					</div>
				</div>

				<dl class="mt-4 grid gap-3 text-sm sm:grid-cols-2 lg:grid-cols-4">
					<div>
						<dt class="text-xs text-slate-500">Created</dt>
						<dd class="mt-0.5 text-slate-800">{formatDateTime(delivery.created_at ?? '')}</dd>
					</div>
					<div>
						<dt class="text-xs text-slate-500">Courier</dt>
						<dd class="mt-0.5 text-slate-800">
							{delivery.driver_name || (delivery.driver_id ? 'Assigned' : 'Awaiting courier')}
						</dd>
					</div>
					{#if delivery.picked_up_at}
						<div>
							<dt class="text-xs text-slate-500">Picked up</dt>
							<dd class="mt-0.5 text-slate-800">{formatDateTime(delivery.picked_up_at)}</dd>
						</div>
					{/if}
					{#if delivery.distance_km}
						<div>
							<dt class="text-xs text-slate-500">Delivery leg</dt>
							<dd class="mt-0.5 text-slate-800">
								{delivery.distance_km} km
								{#if delivery.duration_minutes}· {delivery.duration_minutes} min{/if}
							</dd>
						</div>
					{/if}
				</dl>

				{#if delivery.pickup_proof}
					<div class="mt-4 rounded-lg border border-slate-200 bg-slate-50 p-4">
						<div class="flex flex-wrap items-center justify-between gap-2">
							<p class="text-sm font-medium text-slate-900">Pickup photo</p>
							<div class="flex flex-wrap items-center gap-2">
								{#if delivery.pickup_proof.status}
									<span
										class="rounded-full px-2.5 py-1 text-xs font-medium {delivery.pickup_proof
											.status === 'verified'
											? 'bg-emerald-50 text-emerald-700'
											: delivery.pickup_proof.status === 'rejected'
												? 'bg-red-50 text-red-700'
												: 'bg-amber-50 text-amber-700'}"
									>
										{delivery.pickup_proof.status}
									</span>
								{/if}
								{#if delivery.pickup_proof.taken_at}
									<span class="text-xs text-slate-500">
										{formatDateTime(delivery.pickup_proof.taken_at)}
									</span>
								{/if}
							</div>
						</div>
						{#if delivery.pickup_proof.photo_url}
							<a
								href={delivery.pickup_proof.photo_url}
								target="_blank"
								rel="noopener noreferrer"
								class="mt-3 inline-block"
							>
								<img
									src={delivery.pickup_proof.photo_url}
									alt="Courier pickup proof"
									class="max-h-72 max-w-full rounded-lg border border-slate-200 bg-white object-contain"
									loading="lazy"
								/>
							</a>
							<p class="mt-2 text-xs text-slate-500">
								Open the photo in a new tab if it is too small to check.
							</p>
						{:else}
							<p class="mt-2 text-sm text-slate-600">The proof record has no photo URL.</p>
						{/if}
						{#if delivery.pickup_proof.notes}
							<p class="mt-2 text-sm text-slate-600">
								Courier note: {delivery.pickup_proof.notes}
							</p>
						{/if}
						{#if delivery.pickup_proof.rejection_reason}
							<p class="mt-2 text-sm text-red-700">
								Rejected: {delivery.pickup_proof.rejection_reason}
							</p>
						{/if}
					</div>
				{:else if delivery.status === 'picked_up'}
					<p class="mt-4 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">
						The courier has not uploaded a pickup photo yet. This order cannot be released until
						they do.
					</p>
				{/if}

				{#if ready || delivery.status === 'picked_up'}
					<div class="mt-4 flex flex-wrap items-end gap-3 border-t border-slate-100 pt-4">
						{#if ready}
							<form method="POST" action="?/ready">
								<input type="hidden" name="delivery_id" value={delivery.id} />
								<input type="hidden" name="view" value={data.view} />
								<button
									class="rounded-lg bg-rose-600 px-4 py-2 text-sm font-semibold text-white hover:bg-rose-700"
								>
									Mark packed
								</button>
							</form>
						{/if}

						{#if delivery.status === 'picked_up'}
							<form method="POST" action="?/release">
								<input type="hidden" name="delivery_id" value={delivery.id} />
								<input type="hidden" name="view" value={data.view} />
								<button
									disabled={!release}
									class="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-50"
								>
									Release order
								</button>
							</form>
							<form method="POST" action="?/rejectPickup" class="flex flex-wrap items-end gap-2">
								<input type="hidden" name="delivery_id" value={delivery.id} />
								<input type="hidden" name="view" value={data.view} />
								<label class="text-sm text-slate-600">
									Reason (optional)
									<input
										name="reason"
										maxlength="200"
										disabled={!release}
										placeholder="Wrong order or unreadable photo"
										class="ml-1 rounded-lg border border-slate-300 px-3 py-2 text-sm disabled:bg-slate-100"
									/>
								</label>
								<button
									disabled={!release}
									class="rounded-lg border border-red-200 bg-white px-4 py-2 text-sm font-semibold text-red-700 hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-50"
								>
									Reject pickup photo
								</button>
							</form>
						{/if}
					</div>

					{#if delivery.status === 'picked_up' && !release}
						<p class="mt-3 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">
							{delivery.pickup_proof?.status === 'rejected'
								? 'The last pickup photo was rejected. The courier must upload a new one before this order can be released.'
								: 'Waiting for a pending pickup photo before this order can be released.'}
						</p>
					{/if}
				{/if}

				{#if delivery.vendor_ready_at}
					<p class="mt-3 text-xs text-slate-500">
						Marked packed {formatDateTime(delivery.vendor_ready_at)}.
					</p>
				{/if}
				{#if delivery.out_for_delivery_at}
					<p class="mt-1 text-xs text-slate-500">
						Released {formatDateTime(delivery.out_for_delivery_at)}{delivery.released_by
							? ` by ${delivery.released_by}`
							: ''}.
					</p>
				{/if}
				{#if delivery.delivered_at}
					<p class="mt-1 text-xs text-slate-500">
						Courier completed the dropoff at {formatDateTime(delivery.delivered_at)}.
					</p>
				{/if}
				{#if delivery.customer_confirmed_at}
					<p class="mt-1 text-xs text-slate-500">
						Customer confirmed receipt {formatDateTime(delivery.customer_confirmed_at)}.
					</p>
				{/if}
				{#if delivery.cancelled_at}
					<p class="mt-1 text-xs text-slate-500">
						Cancelled {formatDateTime(delivery.cancelled_at)}.
					</p>
				{/if}
			</article>
		{/each}
	</div>
{/if}
