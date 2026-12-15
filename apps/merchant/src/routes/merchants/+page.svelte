<script lang="ts">
	import type { PageData } from './$types';
	let { data }: { data: PageData } = $props();
</script>

<svelte:head><title>Merchant Stores · eHub</title></svelte:head>

<div class="mb-8 flex items-center justify-between">
	<div>
		<p class="text-sm font-medium text-rose-600">Multi-Service Merchant Workspace</p>
		<h1 class="mt-1 text-3xl font-semibold tracking-tight text-slate-900">Your Stores & Businesses</h1>
		<p class="mt-2 text-sm text-slate-600">Manage your stalls, KYC verification, and multi-service capability enrollments.</p>
	</div>
	<a
		href="/merchants/new"
		class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
	>
		Register New Store
	</a>
</div>

{#if data.error}
	<div class="mb-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
		{data.error}
	</div>
{/if}

{#if data.merchants.length === 0}
	<div class="rounded-xl border border-dashed border-slate-300 bg-white p-12 text-center">
		<h3 class="text-lg font-medium text-slate-900">No merchant stores registered yet</h3>
		<p class="mt-1 text-sm text-slate-500">Register your first store to start offering services across eHub verticals.</p>
		<a
			href="/merchants/new"
			class="mt-4 inline-flex items-center rounded-lg bg-rose-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-rose-700"
		>
			Register Store
		</a>
	</div>
{:else}
	<div class="grid gap-6 md:grid-cols-2 lg:grid-cols-3">
		{#each data.merchants as merchant (merchant.id)}
			<div class="flex flex-col justify-between rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
				<div>
					<div class="flex items-start justify-between gap-4">
						<h3 class="text-xl font-semibold text-slate-900">{merchant.name}</h3>
						<span
							class="rounded-full px-2.5 py-1 text-xs font-medium {merchant.verification_status === 'approved'
								? 'bg-emerald-50 text-emerald-700'
								: merchant.verification_status === 'pending'
									? 'bg-amber-50 text-amber-700'
									: 'bg-slate-100 text-slate-700'}"
						>
							{merchant.verification_status}
						</span>
					</div>
					<p class="mt-2 text-sm text-slate-600 line-clamp-2">{merchant.description || 'No description provided.'}</p>
					<div class="mt-4 space-y-1 text-xs text-slate-500">
						<p>📍 {merchant.address || 'Address not set'}</p>
						<p>📞 {merchant.phone_number || 'Phone not set'}</p>
						<p>✉️ {merchant.email || 'Email not set'}</p>
					</div>
				</div>
				<div class="mt-6 border-t border-slate-100 pt-4 flex items-center justify-between">
					<span class="text-xs font-medium text-slate-500">⭐ {merchant.rating.toFixed(1)} ({merchant.review_count} reviews)</span>
					<a
						href={`/merchants/${merchant.id}`}
						class="text-sm font-semibold text-rose-600 hover:underline"
					>
						Manage Store &rarr;
					</a>
				</div>
			</div>
		{/each}
	</div>
{/if}
