<script lang="ts">
	import type { PageData, ActionData } from './$types';
	let { data, form }: { data: PageData; form: ActionData } = $props();
</script>

<svelte:head><title>Accept store invitation · eHub Merchant</title></svelte:head>

<div class="mx-auto max-w-xl">
	<div class="mb-6">
		<a href="/merchants" class="text-sm font-medium text-rose-600 hover:underline">&larr; Back to stores</a>
	</div>

	<div class="rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
		<h1 class="text-2xl font-semibold tracking-tight text-slate-900">Accept store invitation</h1>
		<p class="mt-2 text-sm text-slate-600">
			An owner has invited you to help run their eHub store. Accepting adds the store to your
			merchant workspace with the assigned role.
		</p>

		{#if form?.success}
			<div class="mt-6 rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800">
				Invitation accepted. The store is now available in your workspace.
			</div>
			<a
				href="/merchants"
				class="mt-5 inline-block rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-rose-700"
			>
				Open my stores
			</a>
		{:else}
			{#if form?.error || data.error}
				<div class="mt-6 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
					{form?.error || data.error}
				</div>
			{/if}

			<form method="POST" action="?/accept" class="mt-6 space-y-4">
				<label class="block text-sm font-medium text-slate-700">
					Invitation token
					<textarea
						name="token"
						rows="3"
						required
						placeholder="Paste the token or one-time link"
						class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
					>{data.token}</textarea>
				</label>
				<button class="rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-rose-700">
					Accept invitation
				</button>
			</form>
		{/if}
	</div>
</div>
