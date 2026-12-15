<script lang="ts">
	import ListingForm from '$lib/components/ListingForm.svelte';
	import type { ActionData } from './$types';

	let { form }: { form: ActionData } = $props();
</script>

<svelte:head><title>New listing · eHub Estay</title></svelte:head>

<div class="mb-6">
	<a href="/listings" class="text-sm font-medium text-slate-500 hover:text-rose-600">← Listings</a>
	<h1 class="mt-2 text-2xl font-semibold tracking-tight text-slate-900">Add a property</h1>
	<p class="mt-1 text-sm text-slate-600">
		Save the basics first. You can add photos and amenities, then publish when everything is ready.
	</p>
</div>

{#if form?.message}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{form.message}
	</div>
{/if}

<form method="POST" class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
	<ListingForm />
	<div class="mt-8 flex items-center justify-end gap-3 border-t border-slate-100 pt-5">
		<a href="/listings" class="text-sm font-medium text-slate-600 hover:text-slate-900">Cancel</a>
		<button
			type="submit"
			class="rounded-lg bg-rose-600 px-5 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
		>
			Create draft
		</button>
	</div>
</form>
