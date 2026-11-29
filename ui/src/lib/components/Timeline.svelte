<script lang="ts">
	// The ore race under the replay: one line per seat (seats 9-10 dashed, as
	// on the map), the victory line, and a strip of markers for the moments
	// that matter. Hover for every seat's ore at that hour; click to jump there.
	import { seatColor, seatDashed } from '$lib/seats';

	export type Marker = { t: number; kind: 'capture' | 'betrayal' | 'pact' | 'eliminated' | 'win'; seat: number; label: string };
	let {
		hours,
		ore,
		names,
		markers,
		now,
		maxH,
		victory,
		onseek
	}: {
		/** Sample hours, ascending. */
		hours: number[];
		/** ore[seat][i] at hours[i]. */
		ore: number[][];
		names: string[];
		markers: Marker[];
		now: number;
		maxH: number;
		victory: number;
		onseek: (h: number) => void;
	} = $props();

	let width = $state(600);
	let box: HTMLDivElement;
	let hover = $state<number | null>(null);
	const H = 150,
		L = 34,
		R = 10,
		T = 8,
		CH = 108, // chart height
		MY = T + CH + 18; // marker row centre
	const span = $derived(Math.max(1, maxH));
	const x = (h: number) => L + (h / span) * (width - L - R);
	const ymax = $derived(Math.max(victory, ...ore.flatMap((s) => s)) * 1.02);
	const y = (v: number) => T + (1 - v / ymax) * CH;
	const path = (s: number[]) => s.map((v, i) => `${i ? 'L' : 'M'}${x(hours[i]).toFixed(1)},${y(v).toFixed(1)}`).join('');
	const MCOL: Record<Marker['kind'], string> = { capture: '', betrayal: '#eb6263', pact: '#0aac23', eliminated: '#93a4b5', win: '#f2c14e' };

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (width = Math.max(280, e.contentRect.width)));
		ro.observe(box);
		return () => ro.disconnect();
	});

	function hourAt(ev: PointerEvent) {
		const r = (ev.currentTarget as SVGElement).getBoundingClientRect();
		return Math.max(0, Math.min(span, ((ev.clientX - r.left - L) / (width - L - R)) * span));
	}
	function move(ev: PointerEvent) {
		if (!hours.length) return;
		const h = hourAt(ev);
		let i = 0;
		while (i < hours.length - 1 && hours[i + 1] <= h) i++;
		hover = i;
	}
	const tipRows = $derived(
		hover === null ? [] : ore.map((s, seat) => ({ seat, v: s[hover!] ?? 0 })).sort((a, b) => b.v - a.v)
	);
	const near = $derived(hover === null ? [] : markers.filter((m) => Math.abs(m.t - hours[hover!]) <= span / 120).slice(0, 4));
</script>

<div bind:this={box} class="relative w-full select-none">
	<svg
		{width}
		height={H}
		role="slider"
		tabindex="0"
		aria-label="Ore over time; click to jump"
		aria-valuemin={0}
		aria-valuemax={span}
		aria-valuenow={now}
		onpointermove={move}
		onpointerleave={() => (hover = null)}
		onclick={(e) => onseek(hourAt(e as unknown as PointerEvent))}
		onkeydown={(e) => {
			if (e.key === 'ArrowRight') onseek(Math.min(span, now + 6));
			else if (e.key === 'ArrowLeft') onseek(Math.max(0, now - 6));
		}}
		class="cursor-pointer"
	>
		{#each [0, 0.5, 1] as f}
			<line x1={L} x2={width - R} y1={y(f * victory)} y2={y(f * victory)} stroke="#2a3846" stroke-width="1" stroke-dasharray={f === 1 ? '4 4' : ''} />
			<text x={L - 5} y={y(f * victory) + 4} text-anchor="end" class="fill-muted text-[10px]">{Math.round(f * victory)}</text>
		{/each}
		<text x={width - R} y={y(victory) - 4} text-anchor="end" class="fill-muted text-[10px]">victory</text>
		{#each ore as s, seat}
			<path d={path(s)} fill="none" stroke={seatColor(seat)} stroke-width="1.5" stroke-dasharray={seatDashed(seat) ? '4 3' : ''} stroke-linejoin="round" opacity={hover === null ? 0.9 : 0.75} />
		{/each}
		<line x1={L} x2={width - R} y1={MY} y2={MY} stroke="#2a3846" />
		{#each markers as m}
			{#if m.kind === 'capture'}
				<line x1={x(m.t)} x2={x(m.t)} y1={MY - 4} y2={MY + 4} stroke={seatColor(m.seat)} stroke-width="1" opacity="0.6" />
			{:else if m.kind === 'pact'}
				<circle cx={x(m.t)} cy={MY} r="3" fill={MCOL.pact} />
			{:else}
				<rect x={x(m.t) - 5} y={MY - 5} width="10" height="10" transform="rotate(45 {x(m.t)} {MY})" fill={MCOL[m.kind]} stroke="#17212b" stroke-width="2" />
			{/if}
		{/each}
		<line x1={x(now)} x2={x(now)} y1={T} y2={H - 4} stroke="#e6edf3" stroke-width="1.5" />
		{#if hover !== null}
			<line x1={x(hours[hover])} x2={x(hours[hover])} y1={T} y2={H - 4} stroke="#5f7183" />
		{/if}
		<text x={L} y={H - 2} class="fill-muted text-[10px]">captures · <tspan fill="#0aac23">● pacts</tspan> · <tspan fill="#eb6263">◆ betrayals</tspan> · eliminations · <tspan fill="#f2c14e">◆ win</tspan></text>
	</svg>
	{#if hover !== null}
		<div
			class="pointer-events-none absolute top-0 z-10 w-48 rounded-md border border-line bg-raised px-2.5 py-1.5 text-xs text-ink shadow-lg"
			style="left:{Math.min(x(hours[hover]) + 12, width - 200)}px"
		>
			<div class="mb-1 text-muted">hour {Math.round(hours[hover])}</div>
			{#each tipRows as r}
				<div class="flex items-center gap-1.5">
					<span class="size-2 rounded-full" style="background:{seatColor(r.seat)}"></span>{names[r.seat]}<b class="ml-auto">{Math.round(r.v)}</b>
				</div>
			{/each}
			{#each near as m}<div class="mt-1 text-muted">{m.label}</div>{/each}
		</div>
	{/if}
</div>
