<script lang="ts">
	import { formatDate, formatMoney } from '$lib/format';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	let publishedCount = $derived(data.listings.filter((listing) => listing.status === 'published').length);
</script>

<svelte:head><title>Host overview · eHub Estay</title></svelte:head>

<div class="mb-8 flex flex-wrap items-end justify-between gap-4">
	<div>
		<p class="text-sm font-medium text-rose-600">Estay host workspace</p>
		<h1 class="mt-1 text-3xl font-semibold tracking-tight text-slate-900">
			{data.profile?.display_name ? `Welcome back, ${data.profile.display_name}` : 'Welcome back'}
		</h1>
		<p class="mt-2 text-sm text-slate-600">
			Manage your properties, availability and booking requests from one place.
		</p>
	</div>
	<a
		href="/listings/new"
		class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
	>
		Add a property
	</a>
</div>

{#if data.error}
	<div class="mb-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
	<div class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
		<p class="text-sm text-slate-500">Listings</p>
		<p class="mt-2 text-3xl font-semibold text-slate-900">{data.listings.length}</p>
		<p class="mt-1 text-xs text-slate-500">{publishedCount} published</p>
	</div>
	<div class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
		<p class="text-sm text-slate-500">Pending requests</p>
		<p class="mt-2 text-3xl font-semibold text-amber-600">{data.pending.length}</p>
		<a href="/bookings?status=pending" class="mt-1 inline-block text-xs font-medium text-rose-600 hover:underline">
			Review requests
		</a>
	</div>
	<div class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
		<p class="text-sm text-slate-500">Upcoming stays</p>
		<p class="mt-2 text-3xl font-semibold text-slate-900">{data.upcoming.length}</p>
	</div>
	<div class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
		<p class="text-sm text-slate-500">Host profile</p>
		<p class="mt-2 truncate text-lg font-semibold text-slate-900">
			{data.profile?.display_name || 'Set your name'}
		</p>
		<a href="/profile" class="mt-1 inline-block text-xs font-medium text-rose-600 hover:underline">
			Edit profile
		</a>
	</div>
</div>

<div class="mt-8 grid gap-6 lg:grid-cols-2">
	<section class="rounded-xl border border-slate-200 bg-white shadow-sm">
		<div class="flex items-center justify-between border-b border-slate-100 px-5 py-4">
			<h2 class="font-semibold text-slate-900">Booking requests</h2>
			<a href="/bookings" class="text-sm font-medium text-rose-600 hover:underline">All bookings</a>
		</div>
		{#if data.pending.length === 0}
			<p class="px-5 py-8 text-sm text-slate-500">No pending requests. New requests will appear here.</p>
		{:else}
			<ul class="divide-y divide-slate-100">
				{#each data.pending.slice(0, 5) as booking (booking.id)}
					<li class="px-5 py-4">
						<div class="flex items-start justify-between gap-3">
							<div>
								<p class="font-medium text-slate-900">{booking.listing_title}</p>
								<p class="mt-1 text-sm text-slate-600">
									{formatDate(booking.check_in)} → {formatDate(booking.check_out)} · {booking.guests}
									guest{booking.guests === 1 ? '' : 's'}
								</p>
							</div>
							<span class="rounded-full bg-amber-50 px-2.5 py-1 text-xs font-medium text-amber-700">
								{formatMoney(booking.total_amount, booking.currency)}
							</span>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</section>

	<section class="rounded-xl border border-slate-200 bg-white shadow-sm">
		<div class="flex items-center justify-between border-b border-slate-100 px-5 py-4">
			<h2 class="font-semibold text-slate-900">Your properties</h2>
			<a href="/listings" class="text-sm font-medium text-rose-600 hover:underline">Manage</a>
		</div>
		{#if data.listings.length === 0}
			<div class="px-5 py-8 text-sm text-slate-500">
				You have not listed a property yet.
				<a href="/listings/new" class="font-medium text-rose-600 hover:underline">Create your first stay</a>.
			</div>
		{:else}
			<ul class="divide-y divide-slate-100">
				{#each data.listings.slice(0, 5) as listing (listing.id)}
					<li class="flex items-center gap-3 px-5 py-3">
						{#if listing.photos[0]}
							<img
								src={listing.photos[0].url}
								alt=""
								class="h-12 w-16 rounded-md object-cover"
								loading="lazy"
							/>
						{:else}
							<div class="flex h-12 w-16 items-center justify-center rounded-md bg-slate-100 text-xs text-slate-400">
								No photo
							</div>
						{/if}
						<div class="min-w-0 flex-1">
							<a href={`/listings/${listing.id}`} class="truncate font-medium text-slate-900 hover:text-rose-600">
								{listing.title}
							</a>
							<p class="text-sm text-slate-500">
								{listing.city || 'Location pending'} · {formatMoney(listing.nightly_price, listing.currency)} / night
							</p>
						</div>
						<span
							class="rounded-full px-2.5 py-1 text-xs font-medium {listing.status === 'published'
								? 'bg-emerald-50 text-emerald-700'
								: listing.status === 'paused'
									? 'bg-amber-50 text-amber-700'
									: 'bg-slate-100 text-slate-600'}"
						>
							{listing.status}
						</span>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
</div>
