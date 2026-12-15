<script lang="ts">
	import type { ActionData, PageData } from './$types';
	import {
		capabilityBadgeClass,
		documentBadgeClass,
		formatDate,
		formatDateTime,
		label,
		verificationBadgeClass
	} from '$lib/status';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	const verificationStatuses = [
		'pending',
		'under_review',
		'documents_requested',
		'document_verified',
		'approved',
		'rejected',
		'suspended'
	];
	const capabilityStatuses = ['pending', 'active', 'suspended'];
</script>

<svelte:head><title>{data.review.merchant.name} · eHub Admin</title></svelte:head>

<div class="mb-6">
	<a href="/verification" class="text-sm font-medium text-indigo-600 hover:underline">
		&larr; Back to verification queue
	</a>
</div>

<div class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<div class="flex flex-wrap items-center gap-3">
				<h1 class="text-3xl font-semibold tracking-tight text-slate-900">
					{data.review.merchant.name}
				</h1>
				<span
					class="rounded-full px-3 py-1 text-xs font-medium {verificationBadgeClass(
						data.review.merchant.verification_status
					)}"
				>
					{label(data.review.merchant.verification_status)}
				</span>
				{#if !data.review.merchant.is_active}
					<span class="rounded-full bg-red-50 px-3 py-1 text-xs font-medium text-red-700">
						Store inactive
					</span>
				{/if}
			</div>
			<p class="mt-2 max-w-2xl text-slate-600">
				{data.review.merchant.description || 'No description provided.'}
			</p>
		</div>
		<div class="text-right text-sm text-slate-500">
			<p>⭐ {data.review.merchant.rating.toFixed(1)} ({data.review.merchant.review_count} reviews)</p>
			<p class="mt-1">Merchant since {formatDate(data.review.merchant.created_at)}</p>
		</div>
	</div>

	<div class="mt-6 grid gap-4 border-t border-slate-100 pt-6 text-sm text-slate-600 sm:grid-cols-2 lg:grid-cols-4">
		<div>
			<span class="font-medium text-slate-700">Owner:</span>
			<p class="mt-1 break-all">{data.review.merchant.owner_id}</p>
		</div>
		<div>
			<span class="font-medium text-slate-700">Email:</span>
			<p class="mt-1">{data.review.merchant.email || 'Not specified'}</p>
		</div>
		<div>
			<span class="font-medium text-slate-700">Phone:</span>
			<p class="mt-1">{data.review.merchant.phone_number || 'Not specified'}</p>
		</div>
		<div>
			<span class="font-medium text-slate-700">Address:</span>
			<p class="mt-1">{data.review.merchant.address || 'Not specified'}</p>
		</div>
	</div>
</div>

{#if form?.error}
	<div class="mt-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{form.error}
	</div>
{/if}
{#if form?.message}
	<div class="mt-6 rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800">
		{form.message}
	</div>
{/if}

<div class="mt-8 grid gap-6 lg:grid-cols-3">
	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Verification decision</h2>
		<p class="mt-1 text-sm text-slate-600">
			Set the store-level state after reviewing the evidence below. This is the status the
			eStay publish gate checks live.
		</p>
		<form method="POST" action="?/updateStatus" class="mt-5 space-y-4">
			<label class="block text-sm font-medium text-slate-700">
				Status
				<select
					name="status"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
				>
					{#each verificationStatuses as status}
						<option value={status} selected={status === data.review.merchant.verification_status}>
							{label(status)}
						</option>
					{/each}
				</select>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Reason
				<textarea
					name="reason"
					rows="3"
					placeholder="Explain the decision for the audit trail."
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
				></textarea>
			</label>
			<button class="rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-indigo-700">
				Save verification status
			</button>
		</form>
	</section>

	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm lg:col-span-2">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div>
				<h2 class="text-lg font-semibold text-slate-900">Capabilities</h2>
				<p class="mt-1 text-sm text-slate-600">
					Activate only the mini-services this store has been approved to operate.
				</p>
			</div>
		</div>
		{#if data.review.capabilities.length === 0}
			<p class="mt-5 rounded-lg border border-dashed border-slate-300 px-4 py-6 text-sm text-slate-500">
				This store has not enrolled in any mini-service yet.
			</p>
		{:else}
			<div class="mt-5 space-y-4">
				{#each data.review.capabilities as capability}
					<div class="rounded-lg border border-slate-200 p-4">
						<div class="flex flex-wrap items-center justify-between gap-2">
							<div class="flex items-center gap-2">
								<p class="font-medium text-slate-900">{label(capability.service_type)}</p>
								<span
									class="rounded-full px-2.5 py-1 text-xs font-medium {capabilityBadgeClass(
										capability.status
									)}"
								>
									{label(capability.status)}
								</span>
							</div>
							{#if capability.review_note}
								<p class="text-xs text-slate-500">Last note: {capability.review_note}</p>
							{/if}
						</div>
						<form method="POST" action="?/updateCapability" class="mt-3 flex flex-wrap items-end gap-2">
							<input type="hidden" name="service_type" value={capability.service_type} />
							<label class="text-xs font-medium text-slate-600">
								Status
								<select
									name="status"
									class="mt-1 rounded-lg border border-slate-300 px-2.5 py-1.5 text-sm text-slate-900 shadow-sm"
								>
									{#each capabilityStatuses as status}
										<option value={status} selected={status === capability.status}>{label(status)}</option>
									{/each}
								</select>
							</label>
							<label class="min-w-48 flex-1 text-xs font-medium text-slate-600">
								Reason
								<input
									name="reason"
									placeholder="Optional reviewer note"
									class="mt-1 w-full rounded-lg border border-slate-300 px-2.5 py-1.5 text-sm text-slate-900 shadow-sm"
								/>
							</label>
							<button class="rounded-lg bg-slate-900 px-3 py-2 text-xs font-semibold text-white hover:bg-slate-800">
								Update
							</button>
						</form>
					</div>
				{/each}
			</div>
		{/if}
	</section>
</div>

<section class="mt-8 rounded-xl border border-slate-200 bg-white shadow-sm">
	<div class="border-b border-slate-100 px-6 py-5">
		<h2 class="text-lg font-semibold text-slate-900">Verification documents</h2>
		<p class="mt-1 text-sm text-slate-600">
			Evidence is URL-backed. Open the file, then record a decision with an optional note.
		</p>
	</div>

	{#if data.review.documents.length === 0}
		<p class="px-6 py-10 text-sm text-slate-500">
			The owner has not submitted any documents yet. Use “Documents requested” above to ask for
			evidence.
		</p>
	{:else}
		<div class="divide-y divide-slate-100">
			{#each data.review.documents as document}
				<div class="px-6 py-5">
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div>
							<div class="flex flex-wrap items-center gap-2">
								<p class="font-medium text-slate-900">{label(document.type)}</p>
								<span
									class="rounded-full px-2.5 py-1 text-xs font-medium {documentBadgeClass(
										document.status
									)}"
								>
									{label(document.status)}
								</span>
							</div>
							<p class="mt-1 text-xs text-slate-500">
								Submitted {formatDateTime(document.created_at)}
								{#if document.reviewed_by}
									· reviewed by {document.reviewed_by}
								{/if}
								{#if document.verified_at}
									· verified {formatDateTime(document.verified_at)}
								{/if}
							</p>
							{#if document.review_notes}
								<p class="mt-2 rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-600">
									{document.review_notes}
								</p>
							{/if}
						</div>
						<a
							href={document.url}
							target="_blank"
							rel="noreferrer"
							class="rounded-lg border border-slate-300 px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
						>
							Open evidence
						</a>
					</div>

					<form method="POST" action="?/reviewDocument" class="mt-4 flex flex-wrap items-end gap-2">
						<input type="hidden" name="document_id" value={document.id} />
						<label class="text-xs font-medium text-slate-600">
							Decision
							<select
								name="status"
								class="mt-1 rounded-lg border border-slate-300 px-2.5 py-1.5 text-sm text-slate-900 shadow-sm"
							>
								<option value="verified" selected={document.status === 'verified'}>Verified</option>
								<option value="rejected" selected={document.status === 'rejected'}>Rejected</option>
								<option value="pending" selected={document.status === 'pending'}>Reset to pending</option>
							</select>
						</label>
						<label class="min-w-64 flex-1 text-xs font-medium text-slate-600">
							Note
							<input
								name="notes"
								placeholder="Optional decision note"
								class="mt-1 w-full rounded-lg border border-slate-300 px-2.5 py-1.5 text-sm text-slate-900 shadow-sm"
							/>
						</label>
						<button class="rounded-lg bg-indigo-600 px-3 py-2 text-xs font-semibold text-white hover:bg-indigo-700">
							Save document decision
						</button>
					</form>
				</div>
			{/each}
		</div>
	{/if}
</section>

<section class="mt-8 rounded-xl border border-slate-200 bg-white shadow-sm">
	<div class="border-b border-slate-100 px-6 py-5">
		<h2 class="text-lg font-semibold text-slate-900">Verification history</h2>
		<p class="mt-1 text-sm text-slate-600">Every status decision is appended to the audit trail.</p>
	</div>
	{#if data.review.logs.length === 0}
		<p class="px-6 py-10 text-sm text-slate-500">No status decisions recorded yet.</p>
	{:else}
		<ol class="divide-y divide-slate-100">
			{#each data.review.logs as entry}
				<li class="flex flex-wrap items-start justify-between gap-3 px-6 py-4 text-sm">
					<div>
						<p class="font-medium text-slate-900">
							{label(entry.old_status || 'new')} → {label(entry.new_status)}
						</p>
						<p class="mt-1 text-slate-600">{entry.reason || 'No reason supplied.'}</p>
					</div>
					<div class="text-right text-xs text-slate-500">
						<p>{entry.actor_id}</p>
						<p>{formatDateTime(entry.created_at)}</p>
					</div>
				</li>
			{/each}
		</ol>
	{/if}
</section>
