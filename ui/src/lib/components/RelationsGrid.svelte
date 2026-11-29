<script lang="ts">
	// Each agent's view of every other agent at the replay time, as the LLM
	// last set it: rows say how the row agent sees the column agent. One
	// sequential single-hue scale per measure; blank = not set yet.
	import Icon from '$lib/components/Icon.svelte';
	import SeatChip from '$lib/components/SeatChip.svelte';
	import { seatColor } from '$lib/seats';

	export type RelUpdate = { seat: number; t: number; relations: { player: number; trust?: number; fear?: number; hostility?: number; betray?: boolean }[] };
	let { updates, names, now }: { updates: RelUpdate[]; names: string[]; now: number } = $props();

	type Measure = 'trust' | 'fear' | 'hostility';
	let measure = $state<Measure>('trust');
	// dark end (low) to light end (high) of one hue, against the dark panel
	const RAMP: Record<Measure, [number, number, number]> = { trust: [51, 140, 237], fear: [210, 142, 5], hostility: [235, 98, 99] };
	const DESC: Record<Measure, string> = {
		trust: 'will they keep their word',
		fear: 'how likely they strike soon',
		hostility: 'how much they want them hurt'
	};

	const grid = $derived.by(() => {
		const n = names.length;
		const g: { v: Record<Measure, number | null>; betray: boolean; t: number | null }[][] = Array.from({ length: n }, () =>
			Array.from({ length: n }, () => ({ v: { trust: null, fear: null, hostility: null }, betray: false, t: null }))
		);
		for (const u of updates) {
			if (u.t > now) continue;
			for (const r of u.relations ?? []) {
				const c = g[u.seat]?.[r.player];
				if (!c) continue;
				for (const m of ['trust', 'fear', 'hostility'] as Measure[]) if (typeof r[m] === 'number') c.v[m] = r[m]!;
				if (typeof r.betray === 'boolean') c.betray = r.betray;
				c.t = u.t;
			}
		}
		return g;
	});
	const color = (v: number | null) => {
		if (v === null) return 'transparent';
		const [r, g, b] = RAMP[measure];
		const k = 0.15 + 0.85 * Math.max(0, Math.min(1, v));
		return `rgb(${Math.round(23 + (r - 23) * k)}, ${Math.round(33 + (g - 33) * k)}, ${Math.round(43 + (b - 43) * k)})`;
	};
	const short = (s: string) => s.replace('agent-', '');
</script>

<div class="space-y-3">
	<div class="flex gap-1 text-xs" role="radiogroup" aria-label="Measure">
		{#each ['trust', 'fear', 'hostility'] as m}
			<button role="radio" aria-checked={measure === m} class="inline-flex items-center gap-1 rounded-md px-2 py-1 {measure === m ? 'bg-raised text-ink' : 'text-muted hover:text-ink'}" onclick={() => (measure = m as Measure)}><Icon path="ui/{m}" size={14} />{m}</button>
		{/each}
	</div>
	<p class="text-xs text-muted">Row agent's {measure} toward the column agent ({DESC[measure]}), as of now. <span class="inline-flex items-center gap-1">Red outline: set to betray <Icon path="ui/betray" size={12} color="#eb6263" /></span></p>
	{#if updates.length === 0}
		<p class="text-sm text-muted">No relation updates in this game (only the ten agents keep relations).</p>
	{:else}
		<table class="border-separate border-spacing-0.5 text-[10px]">
			<thead>
				<tr>
					<th></th>
					{#each names as n, j}<th class="w-6 font-normal" style="color:{seatColor(j)}" title={n}>{short(n)}</th>{/each}
				</tr>
			</thead>
			<tbody>
				{#each grid as row, i}
					<tr>
						<th class="pr-1 text-right font-normal" style="color:{seatColor(i)}" title={names[i]}>{short(names[i])}</th>
						{#each row as c, j}
							<td
								class="size-6 rounded-sm text-center {i === j ? 'bg-raised/40' : ''} {c.betray ? 'ring-2 ring-bad' : ''}"
								style="background:{i === j ? '' : color(c.v[measure])}; {c.v[measure] === null && i !== j ? 'outline:1px dashed #2a3846' : ''}"
								title={i === j ? '' : `${names[i]} → ${names[j]}: ${measure} ${c.v[measure] ?? 'not set'}${c.betray ? ' · betray' : ''}`}
							></td>
						{/each}
					</tr>
				{/each}
			</tbody>
		</table>
		<div class="flex items-center gap-2 text-[10px] text-muted">
			<span>0</span>
			<span class="h-2 w-32 rounded" style="background:linear-gradient(90deg, {color(0)}, {color(1)})"></span>
			<span>1</span>
		</div>
		<div class="flex flex-wrap gap-1">
			{#each names as n, j}<SeatChip seat={j} name={n} />{/each}
		</div>
	{/if}
</div>
