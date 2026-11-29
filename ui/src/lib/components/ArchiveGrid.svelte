<script lang="ts">
	// MAP-Elites archive as a 5x5 heatmap. Sequential single-hue ramp (blue,
	// dark steps); empty cells are outlined, not coloured.
	type Elite = { cell: [number, number]; fitness: number; games: number; desc: [number, number]; genome: Record<string, unknown> };
	let { elites, selected = $bindable(null) }: { elites: Elite[]; selected?: Elite | null } = $props();

	const RAMP = ['#0e3d7e', '#0f4a96', '#1757ac', '#1b64be', '#2370cd', '#257de0', '#338ced', '#519ced', '#6aabf1', '#84b9f3'];
	const BINS = 5;
	const best = $derived(Math.max(0.0001, ...elites.map((e) => e.fitness)));
	const at = (i: number, j: number) => elites.find((e) => e.cell[0] === i && e.cell[1] === j) ?? null;
	const fill = (f: number) => RAMP[Math.min(RAMP.length - 1, Math.floor((f / best) * (RAMP.length - 1)))];
	const ink = (f: number) => ((f / best) * (RAMP.length - 1) >= 6 ? '#0c131a' : '#e6edf3');
	const FIGHT = ['expands', '', '', '', 'fights players'];
	const RIG = ['early rig', '', '', '', 'late / never'];
</script>

<div class="grid grid-cols-[auto_repeat(5,minmax(0,1fr))] gap-0.5 text-xs">
	<div></div>
	{#each Array(BINS) as _, j}
		<div class="pb-1 text-center text-muted">{RIG[j]}</div>
	{/each}
	{#each Array(BINS) as _, i}
		<div class="flex items-center pr-2 text-right text-muted">{FIGHT[i]}</div>
		{#each Array(BINS) as _, j}
			{@const e = at(i, j)}
			{#if e}
				<button
					class="aspect-square rounded-[4px] text-[11px] font-medium outline-offset-2 {selected === e ? 'outline-2 outline-ink' : ''}"
					style="background:{fill(e.fitness)};color:{ink(e.fitness)}"
					title="cell {i},{j}: fitness {e.fitness.toFixed(3)} over {e.games} games"
					onclick={() => (selected = e)}>{e.fitness.toFixed(2)}</button
				>
			{:else}
				<div class="aspect-square rounded-[4px] border border-dashed border-line"></div>
			{/if}
		{/each}
	{/each}
</div>
<div class="mt-3 flex items-center gap-2 text-xs text-muted">
	<span>0</span>
	<div class="h-2 flex-1 rounded-sm" style="background:linear-gradient(90deg,{RAMP.join(',')})"></div>
	<span>{best.toFixed(2)} fitness</span>
</div>
