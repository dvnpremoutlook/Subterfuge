<script lang="ts">
	import LineChart from '$lib/components/LineChart.svelte';
	import { ago } from '$lib/format';
	import { SEAT_COLORS } from '$lib/seats';

	let { data } = $props();
	type M = { steps?: Record<string, number>; entropy?: Record<string, number>; heuristic?: Record<string, number>; reward_std?: number };
	const HEADS = [
		['attack', 'Sending subs'],
		['rig', 'Building rigs'],
		['hire', 'Hiring']
	] as const;
	const latest = $derived(data.updates.at(-1));

	// Rolling mean over the last k updates, so one noisy game does not dominate.
	function rolling(get: (m: M) => number | undefined, k = 20) {
		const raw = data.updates.map((u) => get(u.metrics as M));
		return raw.map((_, i) => {
			const w = raw.slice(Math.max(0, i - k + 1), i + 1).filter((v): v is number => v !== undefined);
			return w.length ? w.reduce((a, b) => a + b, 0) / w.length : null;
		});
	}
	const xs = $derived(data.updates.map((u) => u.version));
	const agreement = $derived(HEADS.map(([h, name], i) => ({ name, color: SEAT_COLORS[i], values: rolling((m) => m.heuristic?.[h]) })));
	const entropy = $derived(HEADS.map(([h, name], i) => ({ name, color: SEAT_COLORS[i], values: rolling((m) => m.entropy?.[h]) })));
	const entMax = $derived(Math.max(0.5, ...entropy.flatMap((s) => s.values.filter((v): v is number => v !== null))) * 1.1);
</script>

<svelte:head><title>Learning · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Learning</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	The ten agents share one tactics network that decides where subs go, which specialists to hire and when to build rigs.
	It reads each agent's view of the others (trust, fear, hostility, betrayal), which the LLM keeps up to date from the chat.
	After every game it is nudged toward the choices of agents that finished above the table's average.
</p>

{#if !latest}
	<div class="card p-6 text-sm text-muted">No training yet. Start a run on the Runs page; the network updates after the first finished game.</div>
{:else}
	<div class="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-4">
		<div class="card p-3"><div class="label">Version</div><div class="text-2xl font-semibold">v{latest.version}</div></div>
		<div class="card p-3"><div class="label">Games learned from</div><div class="text-2xl font-semibold">{latest.games}</div></div>
		<div class="card p-3"><div class="label">Last update</div><div class="text-2xl font-semibold">{ago(latest.created_at)}</div></div>
		<div class="card p-3"><div class="label">Decisions last game</div><div class="text-2xl font-semibold">{Object.values((latest.metrics as M).steps ?? {}).reduce((a, b) => a + b, 0)}</div></div>
	</div>

	<div class="grid gap-6 lg:grid-cols-2">
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Agreement with the hand-written tactics</h2>
			<p class="mb-3 text-xs text-muted">Share of the network's choices that match what the old heuristic would do. It starts near 85-95%; falling means it has found its own play.</p>
			<LineChart {xs} series={agreement} xLabel="v" fmt={(v) => `${Math.round(v * 100)}%`} />
		</section>
		<section class="card min-w-0 p-4">
			<h2 class="font-semibold">Exploration (entropy)</h2>
			<p class="mb-3 text-xs text-muted">How undecided the network is between options. It falls as the network grows confident.</p>
			<LineChart {xs} series={entropy} xLabel="v" max={entMax} />
		</section>
	</div>
{/if}

<h2 class="mt-8 mb-2 text-sm font-semibold text-muted uppercase">Last 50 games</h2>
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
				<tr><td class="td text-muted" colspan="4">No agent games yet.</td></tr>
			{/each}
		</tbody>
	</table>
</div>
