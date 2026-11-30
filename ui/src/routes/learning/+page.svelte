<script lang="ts">
	import LineChart from '$lib/components/LineChart.svelte';
	import { ago, compact } from '$lib/format';
	import { SEAT_COLORS } from '$lib/seats';

	let { data } = $props();
	type M = {
		steps?: Record<string, number>;
		entropy?: Record<string, number>;
		heuristic?: Record<string, number>;
		eval?: Record<string, number>;
	};
	type Row = { model: string; version: number; games: number; created_at: string; metrics: M };
	const rows = $derived(data.updates as unknown as Row[]);
	const tac = $derived(rows.filter((r) => r.model === 'tactics'));
	const dip = $derived(rows.filter((r) => r.model === 'diplomacy'));
	const last = (l: Row[]) => l.at(-1);
	const evals = $derived(tac.filter((r) => r.metrics.eval));
	const ev = $derived(evals.at(-1)?.metrics.eval);

	const HEADS = {
		tactics: [
			['attack', 'Sending subs'],
			['rig', 'Building rigs'],
			['hire', 'Hiring']
		],
		diplomacy: [
			['answer', 'Answering offers'],
			['propose', 'Proposing pacts'],
			['partner', 'Keep / leave / betray'],
			['stance', 'How to regard players']
		]
	} as const;

	// rolling mean over the last k updates, so one noisy batch doesn't dominate
	function rolling(list: Row[], get: (m: M) => number | undefined, k = 10) {
		const raw = list.map((u) => get(u.metrics));
		return raw.map((_, i) => {
			const w = raw.slice(Math.max(0, i - k + 1), i + 1).filter((v): v is number => v !== undefined);
			return w.length ? w.reduce((a, b) => a + b, 0) / w.length : null;
		});
	}
	const agreement = (list: Row[], heads: readonly (readonly [string, string])[]) =>
		heads.map(([h, name], i) => ({ name, color: SEAT_COLORS[i], values: rolling(list, (m) => m.heuristic?.[h]) }));
	const strength = $derived([
		{ name: 'wins vs untrained', color: SEAT_COLORS[0], values: evals.map((r) => r.metrics.eval?.win_vs_start ?? null) },
		{ name: 'score vs untrained', color: SEAT_COLORS[1], values: evals.map((r) => r.metrics.eval?.score_vs_start ?? null) },
		{ name: 'wins vs earlier version', color: SEAT_COLORS[2], values: evals.map((r) => r.metrics.eval?.win_vs_past ?? null) }
	]);
	const betrayals = $derived([{ name: 'betrayals / game', color: SEAT_COLORS[7], values: evals.map((r) => r.metrics.eval?.betrayals_per_game ?? null) }]);
	const betrayMax = $derived(Math.max(1, ...evals.map((r) => r.metrics.eval?.betrayals_per_game ?? 0)) * 1.1);
	const pct = (v: number | undefined) => (v === undefined ? '–' : `${Math.round(v * 100)}%`);
	const t = $derived(data.training);
</script>

<svelte:head><title>Learning · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Learning</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	Two networks, shared by the ten agents. <b class="text-ink">Diplomacy</b> decides pacts, answers, betrayals and how to regard each player;
	<b class="text-ink">tactics</b> reads that and moves the fleet, hires and builds rigs. Both started by copying the scripted personas and the
	hand-written tactics, and learn by self-play: choices of agents that beat the table's average become more likely.
</p>

{#if !last(tac) && !last(dip)}
	<div class="card p-6 text-sm text-muted">No training yet. Start training on the Runs page with a worker running.</div>
{:else}
	<div class="mb-6 grid grid-cols-2 gap-3 lg:grid-cols-5">
		<div class="card p-3"><div class="label">Games trained</div><div class="text-2xl font-semibold">{compact(last(tac)?.games ?? 0)}</div>
			{#if t && t.status === 'running'}<div class="text-xs text-muted">training: {compact(t.games_done)} / {compact(t.games)}</div>{/if}</div>
		<div class="card p-3"><div class="label">Tactics</div><div class="text-2xl font-semibold">v{last(tac)?.version ?? 0}</div><div class="text-xs text-muted">updated {last(tac) ? ago(last(tac)!.created_at) : '–'}</div></div>
		<div class="card p-3"><div class="label">Diplomacy</div><div class="text-2xl font-semibold">v{last(dip)?.version ?? 0}</div><div class="text-xs text-muted">updated {last(dip) ? ago(last(dip)!.created_at) : '–'}</div></div>
		<div class="card p-3"><div class="label">Wins vs untrained</div><div class="text-2xl font-semibold">{pct(ev?.win_vs_start)}</div><div class="text-xs text-muted">50% = no better than the start</div></div>
		<div class="card p-3"><div class="label">Wins vs earlier version</div><div class="text-2xl font-semibold">{pct(ev?.win_vs_past)}</div><div class="text-xs text-muted">above 50% = still improving</div></div>
	</div>

	<div class="grid gap-6 lg:grid-cols-2">
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Strength</h2>
			<p class="mb-3 text-xs text-muted">Evaluation games: the networks play their best choices in half the seats against the untrained networks, or against an earlier version (the oldest in the league, some hundreds of games back). Share of wins (and of score) taken by the current networks; above 50% they're better.</p>
			{#if evals.length > 1}
				<LineChart xs={evals.map((r) => r.games)} series={strength} xLabel="games" fmt={(v) => `${Math.round(v * 100)}%`} />
			{:else}
				<p class="py-8 text-center text-sm text-muted">The first evaluation comes after a few hundred training games.</p>
			{/if}
		</section>
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Betrayals</h2>
			<p class="mb-3 text-xs text-muted">Pacts the current networks broke per evaluation game{ev ? `; pacts signed per game: ${ev.pacts_per_game?.toFixed(1)}` : ''}.</p>
			{#if evals.length > 1}
				<LineChart xs={evals.map((r) => r.games)} series={betrayals} xLabel="games" max={betrayMax} fmt={(v) => v.toFixed(1)} />
			{:else}
				<p class="py-8 text-center text-sm text-muted">Waiting for evaluations.</p>
			{/if}
		</section>
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Diplomacy: agreement with the scripted persona</h2>
			<p class="mb-3 text-xs text-muted">Share of choices matching what the agent's scripted persona would do. Falling means it has found its own diplomacy.</p>
			{#if dip.length > 1}<LineChart xs={dip.map((r) => r.games)} series={agreement(dip, HEADS.diplomacy)} xLabel="games" fmt={(v) => `${Math.round(v * 100)}%`} />{/if}
		</section>
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Tactics: agreement with the hand-written tactics</h2>
			<p class="mb-3 text-xs text-muted">Share of choices matching the old heuristic. Falling means it has found its own play.</p>
			{#if tac.length > 1}<LineChart xs={tac.map((r) => r.games)} series={agreement(tac, HEADS.tactics)} xLabel="games" fmt={(v) => `${Math.round(v * 100)}%`} />{/if}
		</section>
	</div>
{/if}

<h2 class="mt-8 mb-2 text-sm font-semibold text-muted uppercase">Last 50 recorded games</h2>
<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line"><tr><th class="th">Agent</th><th class="th text-right">Wins</th><th class="th text-right">Avg ore</th><th class="th text-right">Avg ports</th></tr></thead>
		<tbody>
			{#each data.wins as w}
				<tr class="border-b border-line/60 last:border-0">
					<td class="td"><a class="text-accent hover:underline" href="/agents/{w.agent}">{w.agent}</a></td>
					<td class="td text-right">{w.wins} / {w.games}</td>
					<td class="td text-right">{w.ore.toFixed(0)}</td>
					<td class="td text-right">{w.ports.toFixed(1)}</td>
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan="4">No recorded agent games yet (Play on the Runs page).</td></tr>
			{/each}
		</tbody>
	</table>
</div>
