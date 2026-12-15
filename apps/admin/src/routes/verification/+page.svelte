<script lang="ts">
	import type { PageData } from './$types';
	import { formatDate, label, verificationBadgeClass } from '$lib/status';

	let { data }: { data: PageData } = $props();

	const statuses = [
		'pending',
		'under_review',
		'documents_requested',
		'document_verified',
		'rejected',
		'approved',
		'suspended'
	];

	let lastPage = $derived(Math.max(1, Math.ceil(data.queue.total / data.pageSize)));

	function pageHref(nextPage: number): string {
		const params = new URLSearchParams();
		if (data.status) params.set('status', data.status);
		if (data.q) params.set('q', data.q);
		params.set('page', String(nextPage));
		return `/verification?${params.toString()}`;
	}
</script>

<svelte:head><title>Verification queue · eHub Admin</title></svelte:head>

<div class="flex flex-wrap items-start justify-between gap-4">
	<div>
		<p class="text-sm font-medium text-indigo-600">Merchant review</p>
		<h1 class="mt-1 text-3xl font-semibold tracking-tight text-slate-900">Verification queue</h1>
		<p class="mt-2 text-sm text-slate-600">
			Filter by state, search by store or owner, and open a merchant to review evidence.
		</p>
	</div>
	<span class="rounded-full bg-indigo-50 px-3 py-1 text-xs font-medium text-indigo-700">
		{data.queue.total} matching
	</span>
</div>

{#if data.error}
	<div class="mt-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<form method="GET" class="mt-8 flex flex-wrap items-end gap-3 rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
	<label class="min-w-48 text-sm font-medium text-slate-700">
		Verification status
		<select
			name="status"
			class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
		>
			<option value="" selected={data.status === ''}>Reviewable (default)</option>
			<option value="all" selected={data.status === 'all'}>All statuses</option>
			{#each statuses as status}
				<option value={status} selected={data.status === status}>{label(status)}</option>
			{/each}
		</select>
	</label>
	<label class="min-w-64 flex-1 text-sm font-medium text-slate-700">
		Search
		<input
			name="q"
			value={data.q}
			placeholder="Store name, owner id, phone or email"
			class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
		/>
	</label>
	<button class="rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-indigo-700">
		Apply filters
	</button>
</form>

<section class="mt-6 rounded-xl border border-slate-200 bg-white shadow-sm">
	{#if data.queue.items.length === 0}
		<p class="px-6 py-12 text-sm text-slate-500">No merchants match these filters.</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="min-w-full divide-y divide-slate-100 text-sm">
				<thead class="bg-slate-50 text-left text-xs font-semibold uppercase tracking-wide text-slate-500">
					<tr>
						<th class="px-6 py-3">Merchant</th>
						<th class="px-6 py-3">Owner contact</th>
						<th class="px-6 py-3">Verification</th>
						<th class="px-6 py-3">Documents</th>
						<th class="px-6 py-3">Last evidence</th>
						<th class="px-6 py-3"></th>
					</tr>
				</thead>
				<tbody class="divide-y divide-slate-100">
					{#each data.queue.items as item}
						<tr class="hover:bg-slate-50">
							<td class="px-6 py-4">
								<p class="font-medium text-slate-900">{item.merchant.name}</p>
								<p class="mt-0.5 text-xs text-slate-500">{item.merchant.id}</p>
							</td>
							<td class="px-6 py-4 text-slate-600">
								<p>{item.merchant.email || 'No email'}</p>
								<p class="text-xs text-slate-500">{item.merchant.phone_number || 'No phone'}</p>
							</td>
							<td class="px-6 py-4">
								<span
									class="rounded-full px-2.5 py-1 text-xs font-medium {verificationBadgeClass(
										item.merchant.verification_status
									)}"
								>
									{label(item.merchant.verification_status)}
								</span>
							</td>
							<td class="px-6 py-4 text-slate-600">
								<p>{item.document_count} total</p>
								<p class="text-xs text-slate-500">
									{item.pending_document_count} pending · {item.rejected_document_count} rejected
								</p>
							</td>
							<td class="px-6 py-4 text-slate-600">{formatDate(item.last_document_at)}</td>
							<td class="px-6 py-4 text-right">
								<a
									href={`/verification/${item.merchant.id}`}
									class="font-medium text-indigo-600 hover:underline"
								>
									Review
								</a>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

{#if data.queue.total > data.pageSize}
	<div class="mt-5 flex items-center justify-between text-sm text-slate-600">
		<span>Page {data.page} of {lastPage}</span>
		<div class="flex gap-2">
			{#if data.page > 1}
				<a
					href={pageHref(data.page - 1)}
					class="rounded-lg border border-slate-300 px-3 py-2 font-medium hover:bg-white"
				>
					Previous
				</a>
			{/if}
			{#if data.page < lastPage}
				<a
					href={pageHref(data.page + 1)}
					class="rounded-lg border border-slate-300 px-3 py-2 font-medium hover:bg-white"
				>
					Next
				</a>
			{/if}
		</div>
	</div>
{/if}
