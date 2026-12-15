<script lang="ts">
	import type { ActionData, PageData } from './$types';

	let { data, form }: { data: PageData; form: ActionData } = $props();
</script>

<svelte:head><title>Host sign in · eHub Estay</title></svelte:head>

<div class="mx-auto flex min-h-screen max-w-lg flex-col justify-center px-5 py-12">
	<div class="mb-8 text-center">
		<p class="text-sm font-semibold uppercase tracking-[0.2em] text-rose-600">eHub Estay</p>
		<h1 class="mt-3 text-3xl font-semibold tracking-tight text-slate-900">Host sign in</h1>
		<p class="mt-2 text-sm text-slate-600">
			Publish your places, manage availability and respond to booking requests.
		</p>
	</div>

	{#if form?.message}
		<div class="mb-5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800">
			{form.message}
		</div>
	{/if}

	<div class="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm">
		<h2 class="text-lg font-semibold text-slate-900">Continue with Firebase</h2>
		<p class="mt-1 text-sm text-slate-500">
			Use the same account you use in the eHub app. We will grant it the host role.
		</p>
		<form method="POST" action="?/firebase" class="mt-5 space-y-4">
			<label class="block text-sm font-medium text-slate-700">
				Email
				<input
					name="email"
					type="email"
					autocomplete="email"
					required
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
				/>
			</label>
			<label class="block text-sm font-medium text-slate-700">
				Password
				<input
					name="password"
					type="password"
					autocomplete="current-password"
					required
					class="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
				/>
			</label>
			<button
				type="submit"
				class="w-full rounded-lg bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-rose-700 disabled:cursor-not-allowed disabled:opacity-50"
				disabled={!data.firebaseConfigured}
			>
				Sign in
			</button>
			{#if !data.firebaseConfigured}
				<p class="text-xs text-amber-700">
					Firebase is not configured. Set <code>FIREBASE_API_KEY</code> in the merchant
					environment.
				</p>
			{/if}
		</form>
	</div>

	{#if data.devSessionsAllowed}
		<details class="mt-6 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm">
			<summary class="cursor-pointer text-sm font-medium text-slate-700">
				Use a development session token
			</summary>
			<p class="mt-2 text-xs text-slate-500">
				For local development without Firebase. Disabled automatically in production unless
				<code>ALLOW_DEV_SESSION=true</code>.
			</p>
			<form method="POST" action="?/token" class="mt-4 space-y-3">
				<textarea
					name="token"
					rows="3"
					required
					placeholder="eyJhbGciOi…"
					class="w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-xs text-slate-900 shadow-sm focus:border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-100"
				></textarea>
				<button
					type="submit"
					class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50"
				>
					Use token
				</button>
			</form>
		</details>
	{/if}
</div>
