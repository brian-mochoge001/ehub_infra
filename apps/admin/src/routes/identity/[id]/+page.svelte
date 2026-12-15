<script lang="ts">
	import type { ActionData, PageData } from './$types';
	import { formatDate, formatDateTime, identityBadgeClass, label } from '$lib/status';
	import type { IdentityEvidence } from '$lib/types';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	const reviewable = $derived(
		data.detail.verification.status === 'pending' || data.detail.verification.status === 'processing'
	);
	const evidenceByKind = $derived.by(() => {
		const map: Record<string, IdentityEvidence> = {};
		for (const item of data.detail.evidence) map[item.kind] = item;
		return map;
	});
	const evidenceKinds = ['front', 'back', 'selfie'] as const;
</script>

<svelte:head><title>Identity review · eHub Admin</title></svelte:head>

<div class="mb-6">
	<a href="/identity" class="text-sm font-medium text-indigo-600 hover:underline">
		← Back to identity queue
	</a>
</div>

{#if form?.error}
	<div class="mb-5 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
		{form.error}
	</div>
{/if}
{#if form?.message}
	<div class="mb-5 rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-700">
		{form.message}
	</div>
{/if}

<div class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<div class="flex flex-wrap items-center gap-3">
				<h1 class="text-3xl font-semibold tracking-tight text-slate-900">National-ID review</h1>
				<span
					class="rounded-full px-2.5 py-1 text-xs font-medium {identityBadgeClass(
						data.detail.verification.status
					)}"
				>
					{label(data.detail.verification.status)}
				</span>
			</div>
			<p class="mt-2 text-sm text-slate-600">
				Verification {data.detail.verification.id} · user {data.detail.verification.user_id}
			</p>
			<p class="mt-1 text-sm text-slate-600">
				Submitted {formatDateTime(data.detail.verification.submitted_at)}
				{#if data.detail.verification.reviewed_at}
					· reviewed {formatDateTime(data.detail.verification.reviewed_at)}
				{/if}
			</p>
		</div>
		<div class="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-800">
			<p class="font-semibold">Private evidence</p>
			<p class="mt-1 max-w-xs">
				Images are streamed through the admin server. Never download, share or retain them outside
				this review. They are deleted after the decision.
			</p>
		</div>
	</div>
</div>

<div class="mt-6 grid gap-6 lg:grid-cols-2">
	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Account and document</h2>
		<dl class="mt-4 grid gap-3 text-sm sm:grid-cols-2">
			<div>
				<dt class="text-slate-500">Account name (auth-service)</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.account_full_name || 'Not set'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Document type</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{label(data.detail.verification.document_type)}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Document number</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.document_number_masked || 'Not recorded'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Provider</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.provider || 'manual'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Verified name</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.verified_full_name || 'Not approved yet'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Date of birth</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.date_of_birth
						? formatDate(data.detail.verification.date_of_birth)
						: 'Not recorded'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">ID expiry</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.id_expiry_date
						? formatDate(data.detail.verification.id_expiry_date)
						: 'Not recorded'}
				</dd>
			</div>
			<div>
				<dt class="text-slate-500">Eligibility expiry</dt>
				<dd class="mt-1 font-medium text-slate-900">
					{data.detail.verification.expires_at
						? formatDateTime(data.detail.verification.expires_at)
						: 'No expiry recorded'}
				</dd>
			</div>
		</dl>
		{#if data.detail.verification.rejection_reason}
			<p class="mt-4 rounded-lg bg-rose-50 px-3 py-2 text-sm text-rose-700">
				Rejection reason: {data.detail.verification.rejection_reason}
			</p>
		{/if}
	</section>

	<section class="rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Evidence</h2>
		<p class="mt-1 text-sm text-slate-600">
			Compare the name, date of birth and document number with the values you enter below. Add an
			expiry date only if the ID prints one.
		</p>
		<div class="mt-4 grid gap-4 sm:grid-cols-2">
			{#each evidenceKinds as kind}
				{@const evidence = evidenceByKind[kind]}
				<div class="overflow-hidden rounded-lg border border-slate-200 bg-slate-50">
					<div class="flex items-center justify-between border-b border-slate-200 px-3 py-2 text-xs font-medium text-slate-600">
						<span>{label(kind)}</span>
						{#if evidence}
							<span>{Math.round(evidence.byte_size / 1024)} KB</span>
						{/if}
					</div>
					{#if evidence}
						<a
							href={`/identity/${data.detail.verification.id}/evidence/${kind}`}
							target="_blank"
							rel="noreferrer"
							class="block"
						>
							<img
								src={`/identity/${data.detail.verification.id}/evidence/${kind}`}
								alt={`${label(kind)} evidence`}
								class="h-48 w-full object-contain"
							/>
						</a>
					{:else}
						<p class="px-3 py-12 text-center text-xs text-slate-500">No image supplied</p>
					{/if}
				</div>
			{/each}
		</div>
	</section>
</div>

{#if reviewable}
	<section class="mt-6 rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Decision</h2>
		<p class="mt-1 text-sm text-slate-600">
			Approval requires an adult date of birth, a name that matches the account name and, when the
			ID prints an expiry date, an unexpired document. The document number is normalized, hashed
			with the service pepper and never stored in clear text. One national ID can verify only one
			account.
		</p>
		<form method="POST" action="?/review" class="mt-5 grid gap-4 sm:grid-cols-2">
			<label class="block text-sm font-medium text-slate-700">
				Decision
				<select
					name="decision"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				>
					<option value="approved">Approve</option>
					<option value="rejected">Reject</option>
				</select>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Full name printed on the ID
				<input
					name="full_name"
					autocomplete="off"
					placeholder="Type exactly as printed"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Document number
				<input
					name="document_number"
					autocomplete="off"
					placeholder="Read from the ID"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Date of birth
				<input
					type="date"
					name="date_of_birth"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				ID expiry date (only if printed)
				<input
					type="date"
					name="id_expiry_date"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Rejection reason (required for rejection)
				<input
					name="rejection_reason"
					placeholder="e.g. name does not match the account"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700 sm:col-span-2">
				Reviewer note (optional, audit only)
				<textarea
					name="review_note"
					rows="3"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm"
				></textarea>
			</label>
			<div class="flex flex-wrap items-center gap-3 sm:col-span-2">
				<button class="rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-indigo-700">
					Save decision
				</button>
				<p class="text-xs text-slate-500">
					This deletes the evidence images after the decision. Approval cannot be undone without
					deleting and re-verifying the identity.
				</p>
			</div>
		</form>
	</section>
{:else}
	<div class="mt-6 rounded-xl border border-slate-200 bg-slate-50 px-5 py-4 text-sm text-slate-600">
		This submission is {label(data.detail.verification.status)} and can no longer be reviewed.
		Only pending or processing submissions accept a decision.
	</div>
{/if}
