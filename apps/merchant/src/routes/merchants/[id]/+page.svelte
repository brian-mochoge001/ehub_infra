<script lang="ts">
	import type { PageData, ActionData } from './$types';
	let { data, form }: { data: PageData; form: ActionData } = $props();

	const availableServices = [
		{ id: 'efood', name: 'eFood & Dining', description: 'Restaurant menu ordering, kitchen readiness, and food delivery.' },
		{ id: 'estay', name: 'eStay Hospitality', description: 'Short-stay accommodations, properties, and calendar booking.' },
		{ id: 'egrocery', name: 'eGrocery & Retail', description: 'Supermarket and retail catalog, inventory, and fulfillment.' },
		{ id: 'elaundry', name: 'eLaundry Services', description: 'Laundry pickup, washing, and drop-off scheduling.' },
		{ id: 'ehealth', name: 'eHealth & Pharmacy', description: 'Prescription fulfillment and wellness items delivery.' }
	];

	const documentTypes = [
		{ id: 'id_proof', label: 'Identity proof' },
		{ id: 'business_license', label: 'Business licence' },
		{ id: 'tax_certificate', label: 'Tax certificate' },
		{ id: 'permit', label: 'Operating permit' },
		{ id: 'other', label: 'Other supporting document' }
	];

	const staffRoleOptions = [
		{ id: 'manager', label: 'Manager', description: 'Orders, pickup approval and store operations.' },
		{ id: 'cashier', label: 'Cashier', description: 'Pickup approval and order queue.' },
		{ id: 'delivery', label: 'Delivery', description: 'Read-only order and delivery visibility.' }
	];

	let capabilityByType = $derived(new Map(data.capabilities.map((c) => [c.service_type, c])));
	let canSubmitVerification = $derived(
		data.isOwner &&
			['pending', 'documents_requested', 'rejected'].includes(data.merchant.verification_status) &&
			data.documents.length > 0
	);

	function label(value: string) {
		return value.replaceAll('_', ' ');
	}

	function roleLabel(value: string) {
		return staffRoleOptions.find((role) => role.id === value)?.label ?? value;
	}

	function invitationLink(token: string) {
		return `${data.origin}/invitations/accept?token=${encodeURIComponent(token)}`;
	}

	function documentBadgeClass(status: string) {
		switch (status) {
			case 'verified':
				return 'bg-emerald-50 text-emerald-700';
			case 'rejected':
				return 'bg-red-50 text-red-700';
			default:
				return 'bg-amber-50 text-amber-700';
		}
	}
</script>

<svelte:head><title>{data.merchant.name} · eHub Merchant</title></svelte:head>

<div class="mb-6">
	<a href="/merchants" class="text-sm font-medium text-rose-600 hover:underline">&larr; Back to stores</a>
</div>

<div class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<div class="flex items-center gap-3">
				<h1 class="text-3xl font-semibold tracking-tight text-slate-900">{data.merchant.name}</h1>
				<span
					class="rounded-full px-3 py-1 text-xs font-medium {data.merchant.verification_status === 'approved'
						? 'bg-emerald-50 text-emerald-700'
						: data.merchant.verification_status === 'pending'
							? 'bg-amber-50 text-amber-700'
							: 'bg-slate-100 text-slate-700'}"
				>
					{data.merchant.verification_status}
				</span>
				<span class="rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700">
					{data.isOwner ? 'Owner' : roleLabel(data.accessRole)}
				</span>
			</div>
			<p class="mt-2 text-slate-600">{data.merchant.description || 'No description provided.'}</p>
		</div>
		<div class="text-right text-sm text-slate-500">
			<p>⭐ {data.merchant.rating.toFixed(1)} rating ({data.merchant.review_count} reviews)</p>
			<p class="mt-1">Member since {new Date(data.merchant.created_at).toLocaleDateString()}</p>
		</div>
	</div>

	<div class="mt-6 grid gap-4 sm:grid-cols-3 border-t border-slate-100 pt-6 text-sm text-slate-600">
		<div>
			<span class="font-medium text-slate-700">Address:</span> {data.merchant.address || 'Not specified'}
		</div>
		<div>
			<span class="font-medium text-slate-700">Phone:</span> {data.merchant.phone_number || 'Not specified'}
		</div>
		<div>
			<span class="font-medium text-slate-700">Email:</span> {data.merchant.email || 'Not specified'}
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

{#if data.isOwner}
	<section class="mt-8 rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<h2 class="text-xl font-semibold text-slate-900">Verification documents</h2>
			<p class="mt-1 max-w-2xl text-sm text-slate-600">
				Add links to your identity, business licence, tax certificate or permit. An admin
				reviews the evidence before your store can be approved. Files must be reachable at a
				public HTTPS URL.
			</p>
		</div>
		<span
			class="rounded-full px-3 py-1 text-xs font-medium {data.merchant.verification_status === 'approved'
				? 'bg-emerald-50 text-emerald-700'
				: data.merchant.verification_status === 'rejected'
					? 'bg-red-50 text-red-700'
					: 'bg-amber-50 text-amber-700'}"
		>
			{label(data.merchant.verification_status)}
		</span>
	</div>

	{#if data.documents.length === 0}
		<p class="mt-5 rounded-lg border border-dashed border-slate-300 px-4 py-6 text-sm text-slate-500">
			No documents added yet. Add at least one document, then submit your store for review.
		</p>
	{:else}
		<div class="mt-5 divide-y divide-slate-100 rounded-lg border border-slate-200">
			{#each data.documents as doc}
				<div class="flex flex-wrap items-start justify-between gap-3 px-4 py-4">
					<div>
						<div class="flex flex-wrap items-center gap-2">
							<p class="font-medium text-slate-900">{label(doc.type)}</p>
							<span class="rounded-full px-2.5 py-1 text-xs font-medium {documentBadgeClass(doc.status)}">
								{label(doc.status)}
							</span>
						</div>
						<p class="mt-1 text-xs text-slate-500">
							Submitted {new Date(doc.created_at).toLocaleDateString()}
							{#if doc.reviewed_by}
								· reviewed by {doc.reviewed_by}
							{/if}
						</p>
						{#if doc.review_notes}
							<p class="mt-2 rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-600">
								{doc.review_notes}
							</p>
						{/if}
					</div>
					<a
						href={doc.url}
						target="_blank"
						rel="noreferrer"
						class="rounded-lg border border-slate-300 px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
					>
						Open document
					</a>
				</div>
			{/each}
		</div>
	{/if}

	<form method="POST" action="?/uploadDocument" class="mt-5 grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto] sm:items-end">
		<label class="text-sm font-medium text-slate-700">
			Document type
			<select
				name="type"
				class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
			>
				{#each documentTypes as type}
					<option value={type.id}>{type.label}</option>
				{/each}
			</select>
		</label>
		<label class="text-sm font-medium text-slate-700">
			Document URL
			<input
				name="url"
				type="url"
				required
				placeholder="https://files.example.com/licence.pdf"
				class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
			/>
		</label>
		<button class="rounded-lg bg-slate-900 px-4 py-2.5 text-sm font-semibold text-white hover:bg-slate-800">
			Add document
		</button>
	</form>

	<div class="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 pt-4">
		<p class="text-sm text-slate-500">
			{#if data.merchant.verification_status === 'under_review'}
				Your evidence is with the review team.
			{:else if data.merchant.verification_status === 'document_verified'}
				Your documents are verified. An admin still needs to approve the store.
			{:else if data.merchant.verification_status === 'approved'}
				Your store is approved.
			{:else}
				Submit when your evidence is complete. The review team may request more documents.
			{/if}
		</p>
		{#if canSubmitVerification}
			<form method="POST" action="?/submitVerification">
				<button class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-rose-700">
					Submit store for review
				</button>
			</form>
		{/if}
	</div>
	</section>
{:else}
	<section class="mt-8 rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-xl font-semibold text-slate-900">Verification</h2>
		<p class="mt-2 text-sm text-slate-600">
			Only the store owner can add evidence, submit the store for verification, or see the
			review history.
		</p>
	</section>
{/if}

<div class="mt-8">
	<h2 class="text-xl font-semibold text-slate-900">Mini-Service Capability Enrollments</h2>
	<p class="mt-1 text-sm text-slate-600">
		{data.isOwner
			? 'Enroll your store in multiple eHub verticals to expand your reach across the super-app.'
			: 'These are the services this store is approved to operate on eHub.'}
	</p>

	<div class="mt-6 grid gap-6 md:grid-cols-2 lg:grid-cols-3">
		{#each availableServices as service}
			{@const capability = capabilityByType.get(service.id)}
			<div class="flex flex-col justify-between rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
				<div>
					<div class="flex items-center justify-between gap-2">
						<h3 class="font-semibold text-slate-900">{service.name}</h3>
						{#if capability?.status === 'active'}
							<span class="rounded-full bg-emerald-50 px-2.5 py-1 text-xs font-medium text-emerald-700">Active</span>
						{:else if capability?.status === 'pending'}
							<span class="rounded-full bg-amber-50 px-2.5 py-1 text-xs font-medium text-amber-700">Awaiting approval</span>
						{:else if capability?.status === 'suspended'}
							<span class="rounded-full bg-red-50 px-2.5 py-1 text-xs font-medium text-red-700">Suspended</span>
						{:else}
							<span class="rounded-full bg-slate-100 px-2.5 py-1 text-xs font-medium text-slate-600">Available</span>
						{/if}
					</div>
					<p class="mt-2 text-sm text-slate-600">{service.description}</p>
					{#if capability?.review_note}
						<p class="mt-2 text-xs text-slate-500">Reviewer note: {capability.review_note}</p>
					{/if}
				</div>
				<div class="mt-6 border-t border-slate-100 pt-4">
					{#if capability}
						<span class="text-xs font-medium {capability.status === 'active' ? 'text-emerald-600' : 'text-amber-600'}">
							{capability.status === 'active'
								? 'Capability active'
								: capability.status === 'suspended'
									? 'Capability suspended'
									: 'An administrator must approve this enrollment'}
						</span>
					{:else if data.isOwner}
						<form method="POST" action="?/enroll">
							<input type="hidden" name="service_type" value={service.id} />
							<button
								type="submit"
								class="w-full rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-slate-800"
							>
								Enroll in {service.name}
							</button>
						</form>
					{:else}
						<span class="text-xs font-medium text-slate-500">Not enrolled</span>
					{/if}
				</div>
			</div>
		{/each}
	</div>
</div>

{#if data.isOwner}
	<section class="mt-8 rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
		<div class="flex flex-wrap items-start justify-between gap-4">
			<div>
				<h2 class="text-xl font-semibold text-slate-900">Store staff</h2>
				<p class="mt-1 max-w-2xl text-sm text-slate-600">
					Invite an existing eHub user by their user id. Managers can run the order queue,
					cashiers can approve pickups, and delivery staff have read-only order visibility.
					Staff access is limited to this store.
				</p>
			</div>
			<span class="rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-600">
				{data.staff.length} member{data.staff.length === 1 ? '' : 's'}
			</span>
		</div>

		{#if form?.invitation_token}
			<div class="mt-5 rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900">
				<p class="font-medium">Invitation for {form.invited_user_id}</p>
				<p class="mt-1">
					Share this one-time link. The invited user must be signed in to accept it:
				</p>
				<code class="mt-2 block break-all rounded bg-white/70 px-2 py-1 text-xs">
					{invitationLink(form.invitation_token)}
				</code>
			</div>
		{/if}

		{#if data.staff.length === 0}
			<p class="mt-5 rounded-lg border border-dashed border-slate-300 px-4 py-6 text-sm text-slate-500">
				No staff invitations yet. The store owner always has full access.
			</p>
		{:else}
			<div class="mt-5 divide-y divide-slate-100 rounded-lg border border-slate-200">
				{#each data.staff as member}
					<div class="px-4 py-4">
						<div class="flex flex-wrap items-start justify-between gap-3">
							<div>
								<div class="flex flex-wrap items-center gap-2">
									<p class="font-medium text-slate-900">{member.user_id}</p>
									<span
										class="rounded-full px-2.5 py-1 text-xs font-medium {member.status === 'active'
											? 'bg-emerald-50 text-emerald-700'
											: member.status === 'invited'
												? 'bg-amber-50 text-amber-700'
												: 'bg-slate-100 text-slate-600'}"
									>
										{label(member.status)}
									</span>
									<span class="text-xs text-slate-500">{roleLabel(member.role)}</span>
								</div>
								<p class="mt-1 text-xs text-slate-500">
									Invited {new Date(member.created_at).toLocaleDateString()}
									{#if member.accepted_at}
										· accepted {new Date(member.accepted_at).toLocaleDateString()}
									{/if}
								</p>
								{#if member.status === 'invited' && member.invitation_token}
									<p class="mt-2 break-all rounded bg-slate-50 px-3 py-2 font-mono text-xs text-slate-600">
										{invitationLink(member.invitation_token)}
									</p>
								{/if}
							</div>
						</div>

						<form
							method="POST"
							action="?/updateStaff"
							class="mt-3 grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
						>
							<input type="hidden" name="staff_id" value={member.id} />
							<label class="text-sm font-medium text-slate-700">
								Role
								<select
									name="role"
									class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
								>
									{#each staffRoleOptions as role}
										<option value={role.id} selected={member.role === role.id}>{role.label}</option>
									{/each}
								</select>
							</label>
							<label class="text-sm font-medium text-slate-700">
								Status
								<select
									name="status"
									class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
								>
									<option value="active" selected={member.status !== 'active'}>Active</option>
									<option value="suspended" selected={member.status === 'suspended'}>Suspended</option>
								</select>
							</label>
							<button class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50">
								Update
							</button>
						</form>
					</div>
				{/each}
			</div>
		{/if}

		<form
			method="POST"
			action="?/inviteStaff"
			class="mt-5 grid gap-3 border-t border-slate-100 pt-5 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_auto] sm:items-end"
		>
			<label class="text-sm font-medium text-slate-700">
				eHub user id
				<input
					name="user_id"
					required
					placeholder="Firebase user id"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
				/>
			</label>
			<label class="text-sm font-medium text-slate-700">
				Role
				<select
					name="role"
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
				>
					{#each staffRoleOptions as role}
						<option value={role.id}>{role.label}</option>
					{/each}
				</select>
			</label>
			<button class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-rose-700">
				Invite staff
			</button>
		</form>
	</section>
{/if}
