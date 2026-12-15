<script lang="ts">
	import type { Listing } from '$lib/estay-types';

	let { listing = null }: { listing?: Listing | null } = $props();

	const propertyTypes = [
		['apartment', 'Apartment'],
		['house', 'House'],
		['villa', 'Villa'],
		['cabin', 'Cabin'],
		['cottage', 'Cottage'],
		['guesthouse', 'Guesthouse'],
		['hotel', 'Hotel / boutique stay'],
		['lodge', 'Lodge'],
		['loft', 'Loft'],
		['studio', 'Studio']
	] as const;

	const inputClass =
		'mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100';
</script>

<div class="space-y-8">
	<section>
		<h2 class="text-lg font-semibold text-slate-900">The stay</h2>
		<p class="mt-1 text-sm text-slate-500">Give guests a clear name and a short, honest description.</p>
		<div class="mt-4 grid gap-4 sm:grid-cols-2">
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Title
				<input name="title" required minlength="5" maxlength="160" value={listing?.title ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Short summary
				<input
					name="summary"
					maxlength="500"
					value={listing?.summary ?? ''}
					placeholder="A quiet garden cottage near the forest"
					class={inputClass}
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Description
				<textarea name="description" rows="6" maxlength="5000" class={inputClass}>{listing?.description ?? ''}</textarea>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Property type
				<select name="property_type" class={inputClass}>
					{#each propertyTypes as [value, label] (value)}
						<option value={value} selected={(listing?.property_type ?? 'apartment') === value}>{label}</option>
					{/each}
				</select>
			</label>
			<label class="flex items-start gap-3 rounded-lg border border-slate-200 bg-slate-50 px-4 py-3 text-sm sm:col-span-1">
				<input
					type="checkbox"
					name="instant_book"
					class="mt-0.5 rounded border-slate-300 text-rose-600 focus:ring-rose-500"
					checked={listing?.instant_book ?? false}
				/>
				<span>
					<span class="font-medium text-slate-800">Instant book</span>
					<span class="block text-slate-500">Confirm guests automatically when dates are free.</span>
				</span>
			</label>
		</div>
	</section>

	<section>
		<h2 class="text-lg font-semibold text-slate-900">Location</h2>
		<p class="mt-1 text-sm text-slate-500">Guests search by city; the exact address is shared after booking.</p>
		<div class="mt-4 grid gap-4 sm:grid-cols-2">
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Street address
				<input name="address_line1" maxlength="200" value={listing?.address_line1 ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Address line 2
				<input name="address_line2" maxlength="200" value={listing?.address_line2 ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				City
				<input name="city" maxlength="100" value={listing?.city ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Region / county
				<input name="region" maxlength="100" value={listing?.region ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Country
				<input name="country" maxlength="100" value={listing?.country ?? 'Kenya'} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Postal code
				<input name="postal_code" maxlength="32" value={listing?.postal_code ?? ''} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Latitude
				<input
					name="latitude"
					type="number"
					step="any"
					min="-90"
					max="90"
					value={listing?.latitude ?? ''}
					class={inputClass}
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Longitude
				<input
					name="longitude"
					type="number"
					step="any"
					min="-180"
					max="180"
					value={listing?.longitude ?? ''}
					class={inputClass}
				/>
			</label>
		</div>
	</section>

	<section>
		<h2 class="text-lg font-semibold text-slate-900">Rooms and capacity</h2>
		<div class="mt-4 grid grid-cols-2 gap-4 sm:grid-cols-4">
			<label class="block text-sm font-medium text-slate-700">
				Guests
				<input name="max_guests" type="number" min="1" max="50" value={listing?.max_guests ?? 2} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Bedrooms
				<input name="bedrooms" type="number" min="0" max="50" value={listing?.bedrooms ?? 1} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Beds
				<input name="beds" type="number" min="1" max="100" value={listing?.beds ?? 1} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Bathrooms
				<input name="bathrooms" type="number" min="0" max="50" step="0.5" value={listing?.bathrooms ?? 1} class={inputClass} />
			</label>
		</div>
	</section>

	<section>
		<h2 class="text-lg font-semibold text-slate-900">Pricing</h2>
		<p class="mt-1 text-sm text-slate-500">All amounts are in Kenyan shillings (KES).</p>
		<div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
			<label class="block text-sm font-medium text-slate-700">
				Nightly price
				<input
					name="nightly_price"
					type="number"
					min="1"
					step="0.01"
					required
					value={listing?.nightly_price ?? ''}
					class={inputClass}
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Cleaning fee
				<input name="cleaning_fee" type="number" min="0" step="0.01" value={listing?.cleaning_fee ?? 0} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Minimum nights
				<input name="min_nights" type="number" min="1" max="365" value={listing?.min_nights ?? 1} class={inputClass} />
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Maximum nights
				<input name="max_nights" type="number" min="1" max="365" value={listing?.max_nights ?? 365} class={inputClass} />
			</label>
		</div>
	</section>
</div>
