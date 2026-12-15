<script lang="ts">
	import type { PageData } from './$types';
	import { formatDate, label, verificationBadgeClass } from '$lib/status';

	let { data }: { data: PageData } = $props();

	const statusOrder = [
		{ status: 'under_review', title: 'Under review' },
		{ status: 'pending', title: 'Not submitted' },
		{ status: 'documents_requested', title: 'Documents requested' },
		{ status: 'document_verified', title: 'Documents verified' },
		{ status: 'rejected', title: 'Rejected' }
	];
</script>

<svelte:head><title>Verification overview · eHub Admin</title></svelte:head>

<div class="flex flex-wrap items-start justify-between gap-4">
	<div>
		<p class="text-sm font-medium text-indigo-600">Vendor onboarding</p>
		<h1 class="mt-1 text-3xl font-semibold tracking-tight text-slate-900">Verification overview</h1>
		<p class="mt-2 max-w-2xl text-sm text-slate-600">
			Review submitted documents, decide merchant verification, and activate mini-service
			capabilities. Decisions are recorded in the merchant audit trail.
		</p>
	</div>
	<a
		href="/verification"
		class="rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-indigo-700"
	>
		Open review queue
	</a>
</div>

{#if data.error}
	<div class="mt-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<div class="mt-8 grid gap-4 sm:grid-cols-2 xl:grid-cols-5">
	{#each statusOrder as item}
		<a
			href={item.status === 'pending' ? '/verification?status=pending' : `/verification?status=${item.status}`}
			class="rounded-xl border border-slate-200 bg-white p-5 shadow-sm transition hover:border-indigo-200 hover:shadow"
		>
			<p class="text-sm font-medium text-slate-500">{item.title}</p>
			<p class="mt-3 text-3xl font-semibold tracking-tight text-slate-900">
				{data.counts[item.status] ?? 0}
			</p>
			<p class="mt-2 text-xs text-slate-500">{label(item.status)}</p>
		</a>
	{/each}
</div>

<section class="mt-10 rounded-xl border border-slate-200 bg-white shadow-sm">
	<div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-6 py-5">
		<div>
			<h2 class="text-lg font-semibold text-slate-900">Latest submissions</h2>
			<p class="mt-1 text-sm text-slate-500">Newest reviewable merchants across all stores.</p>
		</div>
		<span class="rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-600">
			{data.queue.total} in queue
		</span>
	</div>

	{#if data.queue.items.length === 0}
		<p class="px-6 py-10 text-sm text-slate-500">No merchants are waiting for verification.</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="min-w-full divide-y divide-slate-100 text-sm">
				<thead class="bg-slate-50 text-left text-xs font-semibold uppercase tracking-wide text-slate-500">
					<tr>
						<th class="px-6 py-3">Merchant</th>
						<th class="px-6 py-3">Verification</th>
						<th class="px-6 py-3">Documents</th>
						<th class="px-6 py-3">Last evidence</th>
						<th class="px-6 py-3"></th>
					</tr>
				</thead>
				<tbody class="divide-y divide-slate-100">
					{#each data.queue.items.slice(0, 10) as item}
						<tr class="hover:bg-slate-50">
							<td class="px-6 py-4">
								<p class="font-medium text-slate-900">{item.merchant.name}</p>
								<p class="mt-0.5 text-xs text-slate-500">{item.merchant.owner_id}</p>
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
								{item.document_count} total · {item.pending_document_count} pending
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
