<script lang="ts">
	import { formatMoney, statusTone } from '$lib/format';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

<svelte:head><title>Listings · eHub Estay</title></svelte:head>

<div class="mb-6 flex flex-wrap items-end justify-between gap-4">
	<div>
		<h1 class="text-2xl font-semibold tracking-tight text-slate-900">Listings</h1>
		<p class="mt-1 text-sm text-slate-600">Every property you host, including drafts and paused stays.</p>
	</div>
	<a
		href="/listings/new"
		class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
	>
		Add a property
	</a>
</div>

{#if data.error}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<div class="mb-5 flex flex-wrap gap-2">
	{#each [{ value: '', label: 'All' }, { value: 'draft', label: 'Drafts' }, { value: 'published', label: 'Published' }, { value: 'paused', label: 'Paused' }, { value: 'archived', label: 'Archived' }] as filter (filter.value)}
		<a
			href={filter.value ? `/listings?status=${filter.value}` : '/listings'}
			class="rounded-full px-3 py-1.5 text-sm font-medium {data.status === filter.value
				? 'bg-slate-900 text-white'
				: 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}"
		>
			{filter.label}
		</a>
	{/each}
</div>

{#if data.listings.length === 0}
	<div class="rounded-xl border border-dashed border-slate-300 bg-white px-6 py-16 text-center">
		<h2 class="text-lg font-semibold text-slate-900">No properties here yet</h2>
		<p class="mx-auto mt-2 max-w-md text-sm text-slate-600">
			Create a listing with its location, rooms, amenities and photos. You can keep it as a
			draft until it is ready to publish.
		</p>
		<a
			href="/listings/new"
			class="mt-5 inline-block rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-rose-700"
		>
			Create a listing
		</a>
	</div>
{:else}
	<div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
		{#each data.listings as listing (listing.id)}
			<a
				href={`/listings/${listing.id}`}
				class="group overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm transition hover:-translate-y-0.5 hover:shadow-md"
			>
				<div class="aspect-[4/3] bg-slate-100">
					{#if listing.photos[0]}
						<img
							src={listing.photos[0].url}
							alt={listing.photos[0].caption || listing.title}
							class="h-full w-full object-cover"
							loading="lazy"
						/>
					{:else}
						<div class="flex h-full items-center justify-center text-sm text-slate-400">No photo yet</div>
					{/if}
				</div>
				<div class="p-4">
					<div class="flex items-start justify-between gap-2">
						<h2 class="font-semibold text-slate-900 group-hover:text-rose-600">{listing.title}</h2>
						<span class="rounded-full px-2 py-1 text-xs font-medium {statusTone(listing.status)}">
							{listing.status}
						</span>
					</div>
					<p class="mt-1 text-sm text-slate-500">{listing.city || 'Location pending'}</p>
					<div class="mt-3 flex items-center justify-between text-sm">
						<span class="font-medium text-slate-900">
							{formatMoney(listing.nightly_price, listing.currency)}
							<span class="font-normal text-slate-500">/ night</span>
						</span>
						<span class="text-slate-500">
							{listing.max_guests} guest{listing.max_guests === 1 ? '' : 's'} · {listing.bedrooms} bed
							{listing.bedrooms === 1 ? '' : 's'}
						</span>
					</div>
				</div>
			</a>
		{/each}
	</div>
{/if}
