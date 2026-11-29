<script lang="ts">
	import '../app.css';
	import favicon from '$lib/assets/favicon.svg';
	import { page } from '$app/state';

	let { children } = $props();
	const nav = [
		['/', 'Overview'],
		['/games', 'Games'],
		['/agents', 'Agents'],
		['/runs', 'Runs'],
		['/usage', 'Usage'],
		['/rl', 'RL'],
		['/archive', 'Archive']
	];
	const active = (href: string) => (href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href));
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
	<title>Tidebound</title>
</svelte:head>

<header class="sticky top-0 z-20 border-b border-line bg-surface/95 backdrop-blur">
	<div class="mx-auto flex max-w-7xl items-center gap-6 overflow-x-auto px-4 py-3">
		<a href="/" class="shrink-0 font-semibold tracking-[0.2em] text-warn uppercase">Tidebound</a>
		<nav class="flex gap-1">
			{#each nav as [href, label]}
				<a
					{href}
					class="rounded-md px-3 py-1.5 text-sm whitespace-nowrap {active(href) ? 'bg-raised text-ink' : 'text-muted hover:text-ink'}"
					>{label}</a
				>
			{/each}
		</nav>
	</div>
</header>

<main class="mx-auto max-w-7xl px-4 py-6">
	{@render children()}
</main>
