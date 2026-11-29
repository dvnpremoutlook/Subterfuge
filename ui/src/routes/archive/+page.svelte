<script lang="ts">
	import ArchiveGrid from '$lib/components/ArchiveGrid.svelte';
	import { ago } from '$lib/format';

	let { data } = $props();
	type Elite = { cell: [number, number]; fitness: number; games: number; desc: [number, number]; genome: Record<string, unknown> };
	const elites = $derived((data.archive?.data.elites ?? []) as Elite[]);
	let selected = $state<Elite | null>(null);
	$effect(() => {
		selected = elites.reduce<Elite | null>((b, e) => (!b || e.fitness > b.fitness ? e : b), null);
	});
	const knobs = $derived(
		selected
			? Object.entries(selected.genome)
					.filter(([k]) => k !== 'hire_weights')
					.sort(([a], [b]) => a.localeCompare(b))
			: []
	);
	const hires = $derived(
		selected
			? Object.entries((selected.genome.hire_weights ?? {}) as Record<string, number>).sort((a, b) => b[1] - a[1]).slice(0, 6)
			: []
	);
</script>

<svelte:head><title>Archive · Tidebound</title></svelte:head>

<div class="mb-4 flex flex-wrap items-end gap-3">
	<div class="mr-auto">
		<h1 class="text-xl font-semibold">Tuning archive</h1>
		<p class="text-sm text-muted">The best policy genome found for each style of play (MAP-Elites). Written by <code class="font-mono text-xs">tidetune -db</code>.</p>
	</div>
	{#if data.list.length > 1}
		<form>
			<label class="block w-52"><span class="label">Archive</span>
				<select name="name" class="input" onchange={(e) => e.currentTarget.form?.requestSubmit()}>
					{#each data.list as a}<option value={a.name} selected={a.name === data.archive?.name}>{a.name} ({a.cells} cells)</option>{/each}
				</select>
			</label>
		</form>
	{/if}
</div>

{#if !data.archive}
	<div class="card p-6 text-sm text-muted">No archives yet. Run <code class="font-mono text-xs">go run ./cmd/tidetune -db $TIDE_DB -name main</code>.</div>
{:else}
	<div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_380px]">
		<section class="card p-4">
			<div class="mb-3 flex justify-between text-sm text-muted">
				<span><b class="text-ink">{data.archive.name}</b> · {data.archive.data.evals} evaluations · {elites.length} of 25 cells</span>
				<span>{ago(data.archive.updated_at)}</span>
			</div>
			<div class="mb-1 text-xs text-muted">Rows: share of attacks aimed at players · Columns: when the first rig is built</div>
			<div class="max-w-xl"><ArchiveGrid {elites} bind:selected /></div>
		</section>
		<aside class="card p-4">
			{#if selected}
				<h2 class="text-sm font-semibold">Cell {selected.cell[0]},{selected.cell[1]}</h2>
				<p class="mt-1 text-sm text-muted">fitness <b class="text-ink">{selected.fitness.toFixed(3)}</b> over {selected.games} games · attacks on players {Math.round(selected.desc[0] * 100)}% · first rig ≈ {Math.round(selected.desc[1] * 240)} h</p>
				<table class="mt-3 w-full text-sm">
					<tbody>
						{#each knobs as [k, v]}
							<tr class="border-b border-line/60"><td class="py-1 text-muted">{k}</td><td class="py-1 text-right font-mono">{typeof v === 'number' ? v.toFixed(2) : String(v)}</td></tr>
						{/each}
					</tbody>
				</table>
				<h3 class="mt-4 mb-1 text-xs font-medium text-muted uppercase">Top hires</h3>
				<p class="text-sm">{hires.map(([k]) => k).join(', ') || '–'}</p>
			{:else}
				<p class="text-sm text-muted">Pick a cell.</p>
			{/if}
		</aside>
	</div>
	<details class="card mt-4">
		<summary class="cursor-pointer px-4 py-2 text-sm text-muted">Table view</summary>
		<table class="w-full text-sm">
			<thead class="border-b border-line"><tr><th class="th">Cell</th><th class="th text-right">Fitness</th><th class="th text-right">Games</th><th class="th text-right">Attacks on players</th><th class="th text-right">First rig</th></tr></thead>
			<tbody>
				{#each [...elites].sort((a, b) => b.fitness - a.fitness) as e}
					<tr class="border-b border-line/60 last:border-0"><td class="td">{e.cell.join(',')}</td><td class="td text-right">{e.fitness.toFixed(3)}</td><td class="td text-right text-muted">{e.games}</td><td class="td text-right text-muted">{Math.round(e.desc[0] * 100)}%</td><td class="td text-right text-muted">{Math.round(e.desc[1] * 240)} h</td></tr>
				{/each}
			</tbody>
		</table>
	</details>
{/if}
