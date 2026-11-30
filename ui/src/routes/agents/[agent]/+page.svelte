<script lang="ts">
	import WinRateChart from '$lib/components/WinRateChart.svelte';
	import { compact, pct, secs } from '$lib/format';
	import { behaviourLine, kindOf, personaOf } from '$lib/seats';

	let { data } = $props();
	const p = $derived(data.profile);
	const tiles = $derived([
		{ label: 'Games', value: String(p.games) },
		{ label: 'Win rate', value: pct(p.win_rate, 1), sub: `chance ≈ ${pct(data.chance)}` },
		{ label: 'Betray rate', value: pct(p.betray_rate), sub: `${p.pacts_broken} pacts broken` },
		{ label: 'Pacts kept', value: String(p.pacts_kept), sub: `betrayed ${p.times_betrayed}×` },
		{ label: 'Breaks at', value: p.pacts_broken ? `${Math.round(p.mean_breach_h)} h` : '–', sub: 'mean game hour' }
	]);
	const u = $derived(data.usage);
	// its record over its recorded games, which its persona is read from
	const behaviour = $derived.by(() => {
		const p = data.profile as unknown as { games: number; betray_rate: number; reliability: number; pacts_accepted: number; pacts_refused: number };
		return { games: p.games, betray: p.betray_rate, reliable: p.reliability, accept: (p.pacts_accepted + 1) / (p.pacts_accepted + p.pacts_refused + 2) };
	});
</script>

<svelte:head><title>{data.agent} · Tidebound</title></svelte:head>

<div class="mb-4 flex flex-wrap items-baseline gap-3">
	<a href="/agents" class="text-sm text-muted hover:text-ink">← Agents</a>
	<h1 class="text-xl font-semibold">{data.agent}</h1>
	<span class="rounded bg-raised px-2 py-0.5 text-xs text-muted">{kindOf(data.agent)}</span>
	{#if kindOf(data.agent) === 'agent'}<span class="rounded bg-raised px-2 py-0.5 text-xs text-muted" title="Read from how it has played: {behaviourLine(behaviour)}">{personaOf(behaviour)} persona</span>{/if}
	<a href="/games?agent={encodeURIComponent(data.agent)}" class="ml-auto text-sm text-accent hover:underline">All games →</a>
</div>

{#if data.identities.length}
	<section class="card mb-4 p-4">
		<h2 class="label">Who {data.agent} says it is</h2>
		<p class="mt-1 text-sm text-ink">{data.identities[0].text}</p>
		<p class="mt-1 text-xs text-faint">Written by itself after game <a class="text-accent hover:underline" href="/games/{data.identities[0].game_id}">#{data.identities[0].game_id}</a>.</p>
		{#if data.identities.length > 1}
			<details class="mt-2 text-sm">
				<summary class="cursor-pointer text-xs text-muted">Earlier versions ({data.identities.length - 1})</summary>
				<ul class="mt-2 space-y-2">
					{#each data.identities.slice(1) as id}
						<li class="text-muted"><a class="text-accent hover:underline" href="/games/{id.game_id}">#{id.game_id}</a> {id.text}</li>
					{/each}
				</ul>
			</details>
		{/if}
	</section>
{:else if data.agent.startsWith('agent-')}
	<p class="mb-4 text-sm text-muted">No identity yet: {data.agent} writes one about itself after its first game.</p>
{/if}

<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
	{#each tiles as t}
		<div class="card p-4">
			<div class="text-2xl font-semibold">{t.value}</div>
			<div class="mt-1 text-xs text-muted">{t.label}{t.sub ? ` · ${t.sub}` : ''}</div>
		</div>
	{/each}
</div>

{#if u.turns > 0}
	<a href="/usage" class="card mt-3 flex flex-wrap gap-x-6 gap-y-1 px-4 py-3 text-sm text-muted hover:border-accent/60">
		<span><b class="text-ink">{compact((u.prompt + u.output) / Math.max(1, u.games))}</b> tokens per game</span>
		<span><b class="text-ink">{compact(u.prompt / u.turns)}</b> prompt · <b class="text-ink">{compact(u.output / u.turns)}</b> output per decision</span>
		<span><b class="text-ink">{secs(u.latency)}</b> model time per decision</span>
		<span>{u.turns.toLocaleString()} LLM decisions</span>
	</a>
{/if}

<section class="card mt-4 p-4">
	<h2 class="mb-2 text-sm font-semibold">Win rate, rolling over the last {data.window} games</h2>
	<WinRateChart points={data.points} chance={data.chance} />
</section>

<div class="mt-4 grid gap-4 lg:grid-cols-2">
	<section class="card overflow-x-auto">
		<h2 class="border-b border-line px-4 py-2 text-sm font-semibold">Recent games</h2>
		<table class="w-full text-sm">
			<thead class="border-b border-line"><tr><th class="th">Game</th><th class="th">Place</th><th class="th text-right">Ore</th><th class="th text-right">Broke</th><th class="th text-right">Betrayed</th></tr></thead>
			<tbody>
				{#each data.recent as g}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="text-accent hover:underline" href="/games/{g.id}">#{g.id}</a></td>
						<td class="td">{#if g.winner === g.seat}<span class="font-semibold text-warn">★ won</span>{:else}<span class="text-muted">{g.place} of {g.n}{g.alive ? '' : ' · out'}</span>{/if}</td>
						<td class="td text-right text-muted">{Math.round(g.ore ?? 0)}</td>
						<td class="td text-right {g.broke ? 'text-bad' : 'text-muted'}">{g.broke}</td>
						<td class="td text-right text-muted">{g.betrayed}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</section>

	<section class="card overflow-x-auto">
		<h2 class="border-b border-line px-4 py-2 text-sm font-semibold">Pacts with other agents</h2>
		<table class="w-full text-sm">
			<thead class="border-b border-line"><tr><th class="th">With</th><th class="th text-right">Signed</th><th class="th text-right">{data.agent} broke</th><th class="th text-right">They broke</th></tr></thead>
			<tbody>
				{#each data.relations as r}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="hover:text-accent" href="/agents/{encodeURIComponent(r.other)}">{r.other}</a></td>
						<td class="td text-right text-muted">{r.signed}</td>
						<td class="td text-right {r.i_broke ? 'text-bad' : 'text-muted'}">{r.i_broke}</td>
						<td class="td text-right {r.they_broke ? 'text-bad' : 'text-muted'}">{r.they_broke}</td>
					</tr>
				{:else}
					<tr><td class="td text-muted" colspan="4">No pacts signed.</td></tr>
				{/each}
			</tbody>
		</table>
	</section>
</div>

<section class="card mt-4">
	<h2 class="border-b border-line px-4 py-2 text-sm font-semibold">Lessons it reads before each game</h2>
	<ul class="divide-y divide-line/60 text-sm">
		{#each data.lessons as l}
			<li class="flex gap-3 px-4 py-2"><a class="shrink-0 text-accent hover:underline" href="/games/{l.game_id}">#{l.game_id}</a><span class="text-muted">{l.text}</span></li>
		{:else}
			<li class="px-4 py-3 text-muted">No lessons yet.</li>
		{/each}
	</ul>
</section>
