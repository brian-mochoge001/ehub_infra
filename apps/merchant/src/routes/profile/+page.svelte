<script lang="ts">
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();

	let linkedMerchant = $derived(data.merchants.find((merchant) => merchant.id === data.profile?.merchant_id));
	let estayCapability = $derived(data.capabilities.find((capability) => capability.service_type === 'estay'));
	let canPublish = $derived(
		linkedMerchant?.verification_status === 'approved' &&
			linkedMerchant?.is_active === true &&
			estayCapability?.status === 'active'
	);
</script>

<svelte:head><title>Host profile · eHub Estay</title></svelte:head>

<div class="mb-6">
	<h1 class="text-2xl font-semibold tracking-tight text-slate-900">Host profile</h1>
	<p class="mt-1 text-sm text-slate-600">
		This name appears on your listings and stays with every property you publish.
	</p>
</div>

{#if form?.message}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{form.message}
	</div>
{/if}
{#if data.error}
	<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

<form method="POST" class="max-w-2xl rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
	<label class="block text-sm font-medium text-slate-700">
		Display name
		<input
			name="display_name"
			required
			maxlength="120"
			value={data.profile?.display_name ?? ''}
			class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
		/>
	</label>
	<label class="mt-4 block text-sm font-medium text-slate-700">
		About you
		<textarea
			name="bio"
			rows="5"
			maxlength="1000"
			placeholder="Tell guests a little about yourself and how you host."
			class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
		>{data.profile?.bio ?? ''}</textarea>
	</label>
	<div class="mt-6 flex justify-end border-t border-slate-100 pt-5">
		<button class="rounded-lg bg-rose-600 px-5 py-2.5 text-sm font-semibold text-white hover:bg-rose-700">
			Save profile
		</button>
	</div>
</form>

<section class="mt-8 max-w-2xl rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
	<div class="flex flex-wrap items-start justify-between gap-3">
		<div>
			<h2 class="text-lg font-semibold text-slate-900">Vendor store</h2>
			<p class="mt-1 text-sm text-slate-600">
				Your stays publish under a merchant store. The store must be approved and enrolled in
				eStay before a listing can go live.
			</p>
		</div>
		{#if linkedMerchant}
			<span
				class="rounded-full px-3 py-1 text-xs font-medium {canPublish
					? 'bg-emerald-50 text-emerald-700'
					: 'bg-amber-50 text-amber-700'}"
			>
				{canPublish ? 'Ready to publish' : 'Approval pending'}
			</span>
		{/if}
	</div>

	{#if linkedMerchant}
		<div class="mt-4 grid gap-3 rounded-lg border border-slate-100 bg-slate-50 p-4 text-sm sm:grid-cols-3">
			<div>
				<span class="font-medium text-slate-700">Store:</span>
				{linkedMerchant.name}
			</div>
			<div>
				<span class="font-medium text-slate-700">Verification:</span>
				{linkedMerchant.verification_status}
			</div>
			<div>
				<span class="font-medium text-slate-700">eStay capability:</span>
				{estayCapability?.status ?? 'not enrolled'}
			</div>
		</div>
		<a
			href={`/merchants/${linkedMerchant.id}`}
			class="mt-3 inline-block text-sm font-medium text-rose-600 hover:underline"
		>
			Manage verification documents and capabilities &rarr;
		</a>
	{:else}
		<p class="mt-4 rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800">
			No vendor store is linked yet. Publishing will be blocked until you link one.
		</p>
	{/if}

	<form method="POST" action="?/linkMerchant" class="mt-5 flex flex-wrap items-end gap-3">
		<label class="min-w-64 flex-1 text-sm font-medium text-slate-700">
			Linked store
			<select
				name="merchant_id"
				class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
			>
				<option value="">No store linked</option>
				{#each data.merchants as merchant}
					<option value={merchant.id} selected={merchant.id === data.profile?.merchant_id}>
						{merchant.name} — {merchant.verification_status}
					</option>
				{/each}
			</select>
		</label>
		<button class="rounded-lg bg-slate-900 px-5 py-2.5 text-sm font-semibold text-white hover:bg-slate-800">
			Save store link
		</button>
	</form>

	{#if data.merchants.length === 0}
		<p class="mt-3 text-sm text-slate-500">
			You do not own a merchant store yet. <a class="font-medium text-rose-600 hover:underline" href="/merchants/new">Create one</a>
			first, then enroll in eStay.
		</p>
	{/if}
</section>
