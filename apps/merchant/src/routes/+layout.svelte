<script lang="ts">
	import { page } from '$app/state';
	import './layout.css';
	import favicon from '$lib/assets/favicon.svg';

	let { data, children } = $props();

	const navigation = [
		{ href: '/', label: 'Overview' },
		{ href: '/listings', label: 'Listings' },
		{ href: '/bookings', label: 'Bookings' },
		{ href: '/orders', label: 'Order queue' },
		{ href: '/merchants', label: 'Stores & Capabilities' },
		{ href: '/invitations/accept', label: 'Accept invitation' },
		{ href: '/profile', label: 'Host profile' }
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
		<aside
			class="border-b border-slate-200 bg-white lg:min-h-screen lg:w-64 lg:border-r lg:border-b-0"
		>
			<div class="flex items-center justify-between px-6 py-5">
				<a href="/" class="text-lg font-semibold tracking-tight text-rose-600">eHub Estay</a>
				<span class="rounded-full bg-rose-50 px-2 py-1 text-xs font-medium text-rose-700">Host</span
				>
			</div>
			<nav class="flex gap-1 overflow-x-auto px-3 pb-3 lg:flex-col lg:gap-1 lg:px-4 lg:pb-6">
				{#each navigation as item (item.href)}
					<a
						href={item.href}
						class="rounded-lg px-3 py-2 text-sm font-medium whitespace-nowrap transition {isActive(
							item.href
						)
							? 'bg-rose-50 text-rose-700'
							: 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'}"
					>
						{item.label}
					</a>
				{/each}
			</nav>
			<div class="hidden border-t border-slate-200 px-6 py-4 text-xs text-slate-500 lg:block">
				<p class="truncate" title={data.user.id}>{data.user.id}</p>
				<form method="POST" action="/logout" class="mt-3">
					<button type="submit" class="font-medium text-slate-700 hover:text-rose-600"
						>Sign out</button
					>
				</form>
			</div>
		</aside>
		<main class="mx-auto w-full max-w-6xl px-4 py-8 sm:px-6 lg:px-10">
			<div class="mb-6 flex items-center justify-between lg:hidden">
				<p class="truncate text-xs text-slate-500">{data.user.id}</p>
				<form method="POST" action="/logout">
					<button type="submit" class="text-sm font-medium text-slate-700 hover:text-rose-600"
						>Sign out</button
					>
				</form>
			</div>
			{@render children()}
		</main>
	</div>
{:else}
	<main class="min-h-screen bg-slate-50">
		{@render children()}
	</main>
{/if}
