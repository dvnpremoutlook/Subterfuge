<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import SeatChip from '$lib/components/SeatChip.svelte';
	import { ago, compact, pct } from '$lib/format';

	let { data } = $props();

	$effect(() => {
		const id = setInterval(() => invalidateAll(), 3000);
		return () => clearInterval(id);
	});

	const tiles = $derived([
		{ label: 'Games played', value: data.counts.done, href: '/games' },
		{ label: 'Running now', value: data.counts.running, href: '/games?status=running' },
		{ label: 'Queued jobs', value: data.counts.queued, href: '/runs' },
		{ label: 'Agents', value: data.counts.agents, href: '/agents' },
		{ label: `LLM tokens · ${data.counts.llm_turns.toLocaleString()} decisions`, value: compact(data.counts.llm_tokens), href: '/usage' }
	]);
</script>

<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
	{#each tiles as t}
		<a href={t.href} class="card p-4 hover:border-accent/60">
			<div class="text-2xl font-semibold">{typeof t.value === 'number' ? t.value.toLocaleString() : t.value}</div>
			<div class="mt-1 text-xs text-muted">{t.label}</div>
		</a>
	{/each}
</div>

<div class="mt-6 grid gap-6 lg:grid-cols-3">
	<section class="min-w-0 lg:col-span-2">
		<h2 class="mb-2 text-sm font-semibold text-muted uppercase">Live games</h2>
		{#if data.live.length === 0}
			<div class="card p-6 text-sm text-muted">
				No games running. Queue a batch on <a href="/runs" class="text-accent hover:underline">Runs</a>; a worker
				(<code class="font-mono text-xs">go run ./cmd/tideworker</code>) picks it up.
			</div>
		{:else}
			<div class="grid gap-3 sm:grid-cols-2">
				{#each data.live as g}
					<a href="/games/{g.id}" class="card block p-4 hover:border-accent/60">
						<div class="flex items-center justify-between text-sm">
							<span class="font-medium">Game #{g.id}</span>
							<span class="text-xs text-muted">{g.job_label ?? ''}</span>
						</div>
						<div class="mt-2 h-1.5 overflow-hidden rounded-full bg-raised">
							<div class="h-full rounded-full bg-accent" style="width:{Math.min(100, (100 * g.hour) / g.max_hours)}%"></div>
						</div>
						<div class="mt-1 text-xs text-muted">hour {Math.round(g.hour)} of {g.max_hours}</div>
						<div class="mt-2 flex flex-wrap gap-1">
							{#each g.seats as s}<SeatChip seat={s.seat} name={s.agent} />{/each}
						</div>
					</a>
				{/each}
			</div>
		{/if}

		<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">Recently finished</h2>
		<div class="card overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="border-b border-line"><tr><th class="th">Game</th><th class="th">Seats</th><th class="th">Result</th><th class="th">Betrayals</th><th class="th"></th></tr></thead>
				<tbody>
					{#each data.recent as g}
						<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
							<td class="td"><a href="/games/{g.id}" class="text-accent hover:underline">#{g.id}</a></td>
							<td class="td"><div class="flex flex-wrap gap-1">{#each g.seats as s}<SeatChip seat={s.seat} name={s.agent} winner={s.seat === g.winner} />{/each}</div></td>
							<td class="td whitespace-nowrap text-muted">{g.reason} · {Math.round(g.hour)} h</td>
							<td class="td text-muted">{g.breaches}</td>
							<td class="td text-xs whitespace-nowrap text-faint">{ago(g.finished_at)}</td>
						</tr>
					{:else}
						<tr><td class="td text-muted" colspan="5">No finished games yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>

	<section class="min-w-0">
		<h2 class="mb-2 text-sm font-semibold text-muted uppercase">Top agents <span class="font-normal normal-case">(5+ games)</span></h2>
		<div class="card overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="border-b border-line"><tr><th class="th">Agent</th><th class="th text-right">Games</th><th class="th text-right">Win</th><th class="th text-right">Betray</th></tr></thead>
				<tbody>
					{#each data.top as a}
						<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
							<td class="td"><a href="/agents/{encodeURIComponent(a.agent)}" class="hover:text-accent">{a.agent}</a></td>
							<td class="td text-right text-muted">{a.games}</td>
							<td class="td text-right font-medium">{pct(a.win_rate)}</td>
							<td class="td text-right text-muted">{pct(a.betray_rate)}</td>
						</tr>
					{:else}
						<tr><td class="td text-muted" colspan="4">Not enough games yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>
</div>
