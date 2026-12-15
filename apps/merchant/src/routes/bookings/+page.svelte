<script lang="ts">
	import { formatDate, formatMoney, statusTone } from '$lib/format';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	const filters = [
		{ value: '', label: 'All' },
		{ value: 'pending', label: 'Pending' },
		{ value: 'confirmed', label: 'Confirmed' },
		{ value: 'completed', label: 'Completed' },
		{ value: 'declined', label: 'Declined' },
		{ value: 'cancelled', label: 'Cancelled' }
	];
</script>

<svelte:head><title>Bookings · eHub Estay</title></svelte:head>

<div class="mb-6">
	<h1 class="text-2xl font-semibold tracking-tight text-slate-900">Bookings</h1>
	<p class="mt-1 text-sm text-slate-600">Review requests and keep track of every stay across your properties.</p>
</div>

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

<div class="mb-5 flex flex-wrap gap-2">
	{#each filters as filter (filter.value)}
		<a
			href={filter.value ? `/bookings?status=${filter.value}` : '/bookings'}
			class="rounded-full px-3 py-1.5 text-sm font-medium {data.status === filter.value
				? 'bg-slate-900 text-white'
				: 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}"
		>
			{filter.label}
		</a>
	{/each}
</div>

{#if data.bookings.length === 0}
	<div class="rounded-xl border border-dashed border-slate-300 bg-white px-6 py-16 text-center">
		<h2 class="text-lg font-semibold text-slate-900">No bookings in this view</h2>
		<p class="mt-2 text-sm text-slate-600">When a guest requests dates, it will appear here for review.</p>
	</div>
{:else}
	<div class="space-y-4">
		{#each data.bookings as booking (booking.id)}
			<article class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
				<div class="flex flex-wrap items-start justify-between gap-4">
					<div class="min-w-0">
						<div class="flex flex-wrap items-center gap-2">
							<h2 class="font-semibold text-slate-900">{booking.listing_title}</h2>
							<span class="rounded-full px-2.5 py-1 text-xs font-medium {statusTone(booking.status)}">{booking.status}</span>
						</div>
						<p class="mt-1 text-sm text-slate-500">{booking.city || 'Location pending'}</p>
						<p class="mt-3 text-sm text-slate-700">
							{formatDate(booking.check_in)} → {formatDate(booking.check_out)}
							<span class="text-slate-400">·</span>
							{booking.nights} night{booking.nights === 1 ? '' : 's'}
							<span class="text-slate-400">·</span>
							{booking.guests} guest{booking.guests === 1 ? '' : 's'}
						</p>
						<p class="mt-1 text-xs text-slate-500">Guest ref: {booking.guest_user_id}</p>
						{#if booking.guest_note}
							<p class="mt-3 rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-600">{booking.guest_note}</p>
						{/if}
						{#if booking.host_note}
							<p class="mt-2 text-xs text-slate-500">Your note: {booking.host_note}</p>
						{/if}
					</div>
					<div class="text-right">
						<p class="text-lg font-semibold text-slate-900">{formatMoney(booking.total_amount, booking.currency)}</p>
						<p class="text-xs text-slate-500">
							{formatMoney(booking.nightly_price, booking.currency)} × {booking.nights} + fees
						</p>
					</div>
				</div>

				{#if booking.status === 'pending'}
					<div class="mt-4 flex flex-wrap items-end gap-3 border-t border-slate-100 pt-4">
						<form method="POST" action="?/confirm">
							<input type="hidden" name="booking_id" value={booking.id} />
							<button class="rounded-lg bg-emerald-600 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-700">
								Confirm booking
							</button>
						</form>
						<form method="POST" action="?/decline" class="flex flex-wrap items-end gap-2">
							<input type="hidden" name="booking_id" value={booking.id} />
							<label class="text-sm text-slate-600">
								Reason (optional)
								<input name="reason" maxlength="500" placeholder="Dates no longer available" class="ml-1 rounded-lg border border-slate-300 px-3 py-2 text-sm" />
							</label>
							<button class="rounded-lg border border-red-200 bg-white px-4 py-2 text-sm font-semibold text-red-700 hover:bg-red-50">
								Decline
							</button>
						</form>
					</div>
				{/if}
			</article>
		{/each}
	</div>
{/if}
