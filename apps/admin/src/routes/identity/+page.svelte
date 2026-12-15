<script lang="ts">
	import type { PageData } from './$types';
	import { formatDateTime, identityBadgeClass, label } from '$lib/status';

	let { data }: { data: PageData } = $props();

	const statuses = [
		'',
		'pending',
		'processing',
		'approved',
		'rejected',
		'cancelled',
		'expired',
		'superseded'
	];

	let hasNext = $derived(data.queue.verifications.length === data.pageSize);

	function pageHref(nextPage: number): string {
		const params = new URLSearchParams();
		if (data.status) params.set('status', data.status);
		params.set('page', String(nextPage));
		return `/identity?${params.toString()}`;
	}
</script>

<svelte:head><title>Identity review · eHub Admin</title></svelte:head>

<div class="flex flex-wrap items-start justify-between gap-4">
	<div>
		<p class="text-sm font-medium text-indigo-600">Age-gated services</p>
		<h1 class="mt-1 text-3xl font-semibold tracking-tight text-slate-900">Identity review</h1>
		<p class="mt-2 max-w-2xl text-sm text-slate-600">
			Manual national-ID review for eLiquor. Raw evidence is private and is deleted after a
			decision, cancellation or account deletion. Approving records only the verified name,
			date of birth, masked document number and a one-way document hash.
		</p>
	</div>
</div>

{#if data.error}
	<div class="mt-5 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
		{data.error}
	</div>
{/if}

<form method="GET" class="mt-6 flex flex-wrap items-end gap-3 rounded-xl border border-slate-200 bg-white p-4 shadow-sm">
	<label class="text-sm font-medium text-slate-700">
		Status
		<select
			name="status"
			class="mt-1 rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 shadow-sm"
		>
			{#each statuses as status}
				<option value={status} selected={status === data.status}>
					{status ? label(status) : 'All review states'}
				</option>
			{/each}
		</select>
	</label>
	<button class="rounded-lg bg-slate-900 px-4 py-2.5 text-sm font-semibold text-white hover:bg-slate-800">
		Filter
	</button>
</form>

<div class="mt-6 overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
	<div class="border-b border-slate-100 px-6 py-5">
		<h2 class="text-lg font-semibold text-slate-900">Review queue</h2>
		<p class="mt-1 text-sm text-slate-600">
			Oldest submissions first. Pending and processing are shown when no status is selected.
		</p>
	</div>

	{#if data.queue.verifications.length === 0}
		<p class="px-6 py-12 text-sm text-slate-500">No identity submissions match this filter.</p>
	{:else}
		<div class="divide-y divide-slate-100">
			{#each data.queue.verifications as verification}
				<a
					href={`/identity/${verification.id}`}
					class="block px-6 py-5 transition hover:bg-slate-50"
				>
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div class="min-w-0">
							<div class="flex flex-wrap items-center gap-2">
								<p class="font-medium text-slate-900">
									{verification.verified_full_name || 'Name not recorded yet'}
								</p>
								<span
									class="rounded-full px-2.5 py-1 text-xs font-medium {identityBadgeClass(
										verification.status
									)}"
								>
									{label(verification.status)}
								</span>
							</div>
							<p class="mt-1 text-xs text-slate-500">
								User {verification.user_id} · {label(verification.document_type)}
								{#if verification.document_number_masked}
									· {verification.document_number_masked}
								{/if}
							</p>
							<p class="mt-1 text-xs text-slate-500">
								Submitted {formatDateTime(verification.submitted_at)}
								{#if verification.provider}
									· provider {verification.provider}
								{/if}
							</p>
						</div>
						<span class="text-sm font-medium text-indigo-600">Open review →</span>
					</div>
				</a>
			{/each}
		</div>
	{/if}
</div>

<div class="mt-5 flex items-center justify-between text-sm">
	<a
		href={pageHref(Math.max(1, data.page - 1))}
		class="rounded-lg border border-slate-300 px-3 py-2 font-medium text-slate-700 hover:bg-slate-50 {data.page <=
		1
			? 'pointer-events-none opacity-40'
			: ''}"
	>
		← Previous
	</a>
	<p class="text-slate-500">Page {data.page}</p>
	<a
		href={pageHref(data.page + 1)}
		class="rounded-lg border border-slate-300 px-3 py-2 font-medium text-slate-700 hover:bg-slate-50 {!hasNext
			? 'pointer-events-none opacity-40'
			: ''}"
	>
		Next →
	</a>
</div>
