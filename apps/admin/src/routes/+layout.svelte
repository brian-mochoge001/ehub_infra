<script lang="ts">
	import { page } from '$app/state';
	import './layout.css';
	import favicon from '$lib/assets/favicon.svg';

	let { data, children } = $props();

	const navigation = [
		{ href: '/', label: 'Overview' },
		{ href: '/verification', label: 'Verification queue' }
	];

	function isActive(href: string) {
		if (href === '/') {
			return page.url.pathname === '/';
		}
		return page.url.pathname === href || page.url.pathname.startsWith(`${href}/`);
	}
</script>

<svelte:head><link rel="icon" href={favicon} /></svelte:head>

{#if data.user}
	<div class="min-h-screen bg-slate-50 text-slate-900 lg:flex">
		<aside class="border-b border-slate-200 bg-white lg:min-h-screen lg:w-72 lg:border-b-0 lg:border-r">
			<div class="flex items-center justify-between px-6 py-5">
				<a href="/" class="text-lg font-semibold tracking-tight text-indigo-700">eHub Admin</a>
				<span class="rounded-full bg-indigo-50 px-2.5 py-1 text-xs font-medium text-indigo-700">
					Review console
				</span>
			</div>
			<nav class="flex gap-1 overflow-x-auto px-4 pb-4 lg:flex-col lg:overflow-visible">
				{#each navigation as item}
					<a
						href={item.href}
						class="whitespace-nowrap rounded-lg px-3 py-2 text-sm font-medium {isActive(item.href)
							? 'bg-indigo-50 text-indigo-700'
							: 'text-slate-600 hover:bg-slate-50 hover:text-slate-900'}"
					>
						{item.label}
					</a>
				{/each}
			</nav>
			<div class="border-t border-slate-100 px-6 py-5">
				<p class="text-xs font-medium uppercase tracking-wide text-slate-400">Signed in as</p>
				<p class="mt-1 truncate text-sm font-medium text-slate-700">{data.user.id}</p>
				<p class="mt-1 text-xs text-slate-500">{data.user.roles.join(' · ')}</p>
				<form method="POST" action="/logout" class="mt-4">
					<button
						type="submit"
						class="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50"
					>
						Sign out
					</button>
				</form>
			</div>
		</aside>
		<main class="flex-1 px-5 py-8 lg:px-10 lg:py-10">
			{@render children()}
		</main>
	</div>
{:else}
	{@render children()}
{/if}
