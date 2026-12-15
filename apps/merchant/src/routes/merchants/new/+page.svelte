<script lang="ts">
	import type { ActionData } from './$types';
	let { form }: { form: ActionData } = $props();
</script>

<svelte:head><title>Register Store · eHub</title></svelte:head>

<div class="mx-auto max-w-2xl">
	<div class="mb-6">
		<a href="/merchants" class="text-sm font-medium text-rose-600 hover:underline">&larr; Back to stores</a>
		<h1 class="mt-2 text-3xl font-semibold tracking-tight text-slate-900">Register Merchant Store</h1>
		<p class="mt-1 text-sm text-slate-600">Provide your store details to begin selling across eHub mini-services.</p>
	</div>

	{#if form?.error}
		<div class="mb-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
			{form.error}
		</div>
	{/if}

	<form method="POST" class="space-y-6 rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
		<div>
			<label for="name" class="block text-sm font-medium text-slate-700">Store Name *</label>
			<input
				type="text"
				id="name"
				name="name"
				required
				class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-1 focus:ring-rose-500"
				placeholder="e.g. Gourmet Kitchen & Deli"
			/>
		</div>

		<div>
			<label for="description" class="block text-sm font-medium text-slate-700">Description</label>
			<textarea
				id="description"
				name="description"
				rows="3"
				class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-1 focus:ring-rose-500"
				placeholder="Briefly describe your business and offerings..."
			></textarea>
		</div>

		<div class="grid gap-6 sm:grid-cols-2">
			<div>
				<label for="phone_number" class="block text-sm font-medium text-slate-700">Phone Number</label>
				<input
					type="tel"
					id="phone_number"
					name="phone_number"
					class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-1 focus:ring-rose-500"
					placeholder="+254 700 000000"
				/>
			</div>

			<div>
				<label for="email" class="block text-sm font-medium text-slate-700">Business Email</label>
				<input
					type="email"
					id="email"
					name="email"
					class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-1 focus:ring-rose-500"
					placeholder="store@example.com"
				/>
			</div>
		</div>

		<div>
			<label for="address" class="block text-sm font-medium text-slate-700">Business Address / Location</label>
			<input
				type="text"
				id="address"
				name="address"
				class="mt-1 block w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-1 focus:ring-rose-500"
				placeholder="Street, Building, City"
			/>
		</div>

		<div class="flex justify-end gap-4 pt-4 border-t border-slate-100">
			<a
				href="/merchants"
				class="rounded-lg px-4 py-2 text-sm font-semibold text-slate-600 hover:bg-slate-100"
			>
				Cancel
			</a>
			<button
				type="submit"
				class="rounded-lg bg-rose-600 px-6 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
			>
				Register Store
			</button>
		</div>
	</form>
</div>
