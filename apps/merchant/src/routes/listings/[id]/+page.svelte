<script lang="ts">
	import ListingForm from '$lib/components/ListingForm.svelte';
	import { formatDate, formatMoney, statusTone } from '$lib/format';
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	let groupedAmenities = $derived.by(() => {
		const groups = new Map<string, { key: string; label: string }[]>();
		for (const amenity of data.amenities) {
			const list = groups.get(amenity.category) ?? [];
			list.push({ key: amenity.key, label: amenity.label });
			groups.set(amenity.category, list);
		}
		return [...groups.entries()];
	});

	let selectedAmenities = $derived(new Set(data.listing.amenities.map((amenity) => amenity.key)));
	let blocked = $derived(data.blocks.filter((block) => block.kind === 'blocked'));
	let booked = $derived(data.blocks.filter((block) => block.kind === 'booked'));
</script>

<svelte:head><title>{data.listing.title} · eHub Estay</title></svelte:head>

<div class="mb-6">
	<a href="/listings" class="text-sm font-medium text-slate-500 hover:text-rose-600">← Listings</a>
	<div class="mt-2 flex flex-wrap items-start justify-between gap-4">
		<div>
			<div class="flex flex-wrap items-center gap-3">
				<h1 class="text-2xl font-semibold tracking-tight text-slate-900">{data.listing.title}</h1>
				<span class="rounded-full px-2.5 py-1 text-xs font-medium {statusTone(data.listing.status)}">
					{data.listing.status}
				</span>
			</div>
			<p class="mt-1 text-sm text-slate-600">
				{data.listing.city || 'Location pending'} · {formatMoney(data.listing.nightly_price, data.listing.currency)}
				/ night
			</p>
		</div>
		<div class="flex flex-wrap gap-2">
			{#if data.listing.status === 'published'}
				<form method="POST" action="?/status">
					<input type="hidden" name="status" value="paused" />
					<button class="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50">
						Pause
					</button>
				</form>
			{:else if data.listing.status !== 'archived'}
				<form method="POST" action="?/status">
					<input type="hidden" name="status" value="published" />
					<button class="rounded-lg bg-emerald-600 px-3 py-2 text-sm font-semibold text-white hover:bg-emerald-700">
						Publish
					</button>
				</form>
			{/if}
			{#if data.listing.status !== 'archived'}
				<form method="POST" action="?/status">
					<input type="hidden" name="status" value="archived" />
					<button class="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm font-semibold text-slate-600 hover:bg-slate-50">
						Archive
					</button>
				</form>
			{/if}
		</div>
	</div>
</div>

{#if form?.message}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{form.message}
	</div>
{/if}

{#if data.listing.status === 'draft'}
	<div class="mb-5 rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800">
		This listing is a draft. Add at least one photo, a full address and map coordinates, then publish it.
		Publishing also requires an approved vendor store with an active eStay capability; manage that on your
		<a class="font-medium text-rose-600 hover:underline" href="/profile">host profile</a>.
	</div>
{/if}

<div class="space-y-6">
	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<form method="POST" action="?/save">
			<ListingForm listing={data.listing} />
			<div class="mt-8 flex justify-end border-t border-slate-100 pt-5">
				<button class="rounded-lg bg-rose-600 px-5 py-2.5 text-sm font-semibold text-white hover:bg-rose-700">
					Save changes
				</button>
			</div>
		</form>
	</section>

	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div>
				<h2 class="text-lg font-semibold text-slate-900">Photos</h2>
				<p class="mt-1 text-sm text-slate-500">The cover photo is used in search results. Up to 30 photos.</p>
			</div>
			<p class="text-sm text-slate-500">{data.listing.photos.length} / 30</p>
		</div>

		{#if data.listing.photos.length > 0}
			<div class="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{#each data.listing.photos as photo (photo.id)}
					<div class="overflow-hidden rounded-lg border border-slate-200">
						<div class="aspect-[4/3] bg-slate-100">
							<img src={photo.url} alt={photo.caption || data.listing.title} class="h-full w-full object-cover" loading="lazy" />
						</div>
						<div class="space-y-2 p-3">
							<div class="flex items-center justify-between gap-2">
								<p class="truncate text-sm text-slate-600">{photo.caption || 'No caption'}</p>
								{#if photo.is_cover}
									<span class="rounded-full bg-rose-50 px-2 py-0.5 text-xs font-medium text-rose-700">Cover</span>
								{/if}
							</div>
							<div class="flex items-center gap-3">
								{#if !photo.is_cover}
									<form method="POST" action="?/setCover">
										<input type="hidden" name="photo_id" value={photo.id} />
										<button class="text-xs font-medium text-slate-600 hover:text-rose-600">Make cover</button>
									</form>
								{/if}
								<form method="POST" action="?/deletePhoto">
									<input type="hidden" name="photo_id" value={photo.id} />
									<button class="text-xs font-medium text-red-600 hover:underline">Remove</button>
								</form>
							</div>
						</div>
					</div>
				{/each}
			</div>
		{/if}

		<form method="POST" action="?/addPhoto" class="mt-5 grid gap-3 rounded-lg bg-slate-50 p-4 sm:grid-cols-[1fr_1fr_auto_auto] sm:items-end">
			<label class="block text-sm font-medium text-slate-700">
				Image URL
				<input name="url" type="url" required placeholder="https://…" class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm" />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Caption
				<input name="caption" maxlength="200" class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm" />
			</label>
			<label class="flex items-center gap-2 pb-2 text-sm text-slate-700">
				<input type="checkbox" name="is_cover" class="rounded border-slate-300 text-rose-600 focus:ring-rose-500" />
				Cover
			</label>
			<button class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50">
				Add photo
			</button>
		</form>
	</section>

	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Amenities</h2>
		<p class="mt-1 text-sm text-slate-500">Select everything guests can use during their stay.</p>
		<form method="POST" action="?/amenities" class="mt-5">
			<div class="grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
				{#each groupedAmenities as [category, items] (category)}
					<fieldset>
						<legend class="text-sm font-semibold capitalize text-slate-800">{category.replaceAll('_', ' ')}</legend>
						<div class="mt-2 space-y-2">
							{#each items as amenity (amenity.key)}
								<label class="flex items-center gap-2 text-sm text-slate-600">
									<input
										type="checkbox"
										name="amenities"
										value={amenity.key}
										checked={selectedAmenities.has(amenity.key)}
										class="rounded border-slate-300 text-rose-600 focus:ring-rose-500"
									/>
									{amenity.label}
								</label>
							{/each}
						</div>
					</fieldset>
				{/each}
			</div>
			<div class="mt-5 flex justify-end border-t border-slate-100 pt-4">
				<button class="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white hover:bg-slate-800">
					Save amenities
				</button>
			</div>
		</form>
	</section>

	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div>
				<h2 class="text-lg font-semibold text-slate-900">Availability</h2>
				<p class="mt-1 text-sm text-slate-500">
					Next 180 days. Booked nights come from confirmed or pending stays; blackouts are yours.
				</p>
			</div>
			<div class="flex gap-3 text-xs text-slate-500">
				<span class="flex items-center gap-1"><span class="h-2.5 w-2.5 rounded-full bg-rose-500"></span>Booked</span>
				<span class="flex items-center gap-1"><span class="h-2.5 w-2.5 rounded-full bg-slate-400"></span>Blocked</span>
			</div>
		</div>

		<form method="POST" action="?/addBlock" class="mt-5 grid gap-3 rounded-lg bg-slate-50 p-4 sm:grid-cols-[1fr_1fr_1fr_auto] sm:items-end">
			<label class="block text-sm font-medium text-slate-700">
				From
				<input name="start_date" type="date" required min={data.from} class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm" />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				To (checkout)
				<input name="end_date" type="date" required min={data.from} class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm" />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Note
				<input name="note" maxlength="200" placeholder="Maintenance" class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm" />
			</label>
			<button class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50">
				Block dates
			</button>
		</form>

		<div class="mt-5 space-y-2">
			{#each booked as block (`booked-${block.start_date}-${block.end_date}`)}
				<div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-100 bg-rose-50 px-4 py-3 text-sm">
					<span class="font-medium text-rose-800">{formatDate(block.start_date)} → {formatDate(block.end_date)}</span>
					<span class="text-xs font-medium text-rose-700">Booked</span>
				</div>
			{/each}
			{#each blocked as block (block.id)}
				<div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200 px-4 py-3 text-sm">
					<div>
						<span class="font-medium text-slate-800">{formatDate(block.start_date)} → {formatDate(block.end_date)}</span>
						{#if block.note}<span class="ml-2 text-slate-500">{block.note}</span>{/if}
					</div>
					<form method="POST" action="?/deleteBlock">
						<input type="hidden" name="block_id" value={block.id} />
						<button class="text-xs font-medium text-red-600 hover:underline">Remove</button>
					</form>
				</div>
			{/each}
			{#if booked.length === 0 && blocked.length === 0}
				<p class="py-6 text-sm text-slate-500">No booked or blocked dates in this window.</p>
			{/if}
		</div>

		{#if data.calendarBookings.length > 0}
			<div class="mt-6 border-t border-slate-100 pt-5">
				<h3 class="text-sm font-semibold text-slate-800">Stays in this window</h3>
				<ul class="mt-3 divide-y divide-slate-100">
					{#each data.calendarBookings as booking (booking.id)}
						<li class="flex flex-wrap items-center justify-between gap-2 py-3 text-sm">
							<div>
								<span class="font-medium text-slate-800">{formatDate(booking.check_in)} → {formatDate(booking.check_out)}</span>
								<span class="ml-2 text-slate-500">{booking.guests} guest{booking.guests === 1 ? '' : 's'}</span>
							</div>
							<div class="flex items-center gap-3">
								<span class="text-slate-700">{formatMoney(booking.total_amount, booking.currency)}</span>
								<span class="rounded-full px-2 py-0.5 text-xs font-medium {statusTone(booking.status)}">{booking.status}</span>
							</div>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	</section>
</div>
