<script lang="ts">
	// A few series on one 0..max axis, with a legend, direct end labels and a
	// crosshair tooltip. Colours follow the series (fixed order), never rank.
	type Series = { name: string; color: string; values: (number | null)[] };
	let {
		xs,
		series,
		xLabel,
		fmt = (v: number) => v.toFixed(2),
		max = 1,
		ref = undefined,
		legend = true
	}: {
		xs: number[];
		series: Series[];
		xLabel: string;
		fmt?: (v: number) => string;
		max?: number;
		/** A dashed reference line, e.g. 50% = "no better". */
		ref?: { value: number; label: string };
		/** Hide the legend for a single series (the heading names it). */
		legend?: boolean;
	} = $props();

	let width = $state(600);
	let box: HTMLDivElement;
	let hover = $state<number | null>(null);
	const H = 220,
		L = 40,
		R = $derived(Math.min(170, Math.max(60, 12 + 6.2 * Math.max(0, ...series.map((x) => x.name.length))))),
		T = 12,
		B = 28;
	const x = (i: number) => L + (xs.length <= 1 ? 0 : (i / (xs.length - 1)) * (width - L - R));
	const y = (v: number) => T + (1 - v / max) * (H - T - B);
	const path = (vals: (number | null)[]) => {
		let d = '',
			pen = false;
		vals.forEach((v, i) => {
			if (v === null) return void (pen = false);
			d += `${pen ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`;
			pen = true;
		});
		return d;
	};
	const last = (vals: (number | null)[]) => {
		for (let i = vals.length - 1; i >= 0; i--) if (vals[i] !== null) return i;
		return -1;
	};
	// End labels, pushed apart vertically so close lines do not overprint.
	const labels = $derived.by(() => {
		const ls = series
			.map((s) => ({ name: s.name, i: last(s.values) }))
			.filter((l) => l.i >= 0)
			.map((l) => ({ ...l, x: x(l.i) + 6, y: y(series.find((s) => s.name === l.name)!.values[l.i]!) + 4 }))
			.sort((a, b) => a.y - b.y);
		for (let k = 1; k < ls.length; k++) ls[k].y = Math.max(ls[k].y, ls[k - 1].y + 13);
		return ls;
	});
	const ticks = $derived([0, 0.25, 0.5, 0.75, 1].map((t) => t * max));

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (width = Math.max(280, e.contentRect.width)));
		ro.observe(box);
		return () => ro.disconnect();
	});

	function move(ev: PointerEvent) {
		const r = (ev.currentTarget as SVGElement).getBoundingClientRect();
		if (xs.length < 2) return (hover = xs.length ? 0 : null);
		hover = Math.max(0, Math.min(xs.length - 1, Math.round(((ev.clientX - r.left - L) / (width - L - R)) * (xs.length - 1))));
	}
</script>

<div bind:this={box} class="relative w-full">
	<div class="mb-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted" class:hidden={!legend}>
		{#each series as s}<span class="inline-flex items-center gap-1.5"><span class="h-0.5 w-4 rounded" style="background:{s.color}"></span>{s.name}</span>{/each}
	</div>
	<svg {width} height={H} role="img" aria-label="{series.map((s) => s.name).join(', ')} by {xLabel}" onpointermove={move} onpointerleave={() => (hover = null)}>
		{#each ticks as t}
			<line x1={L} x2={width - R} y1={y(t)} y2={y(t)} stroke="#2a3846" stroke-width="1" />
			<text x={L - 6} y={y(t) + 4} text-anchor="end" class="fill-muted text-[11px]">{fmt(t)}</text>
		{/each}
		{#if ref}
			<line x1={L} x2={width - R} y1={y(ref.value)} y2={y(ref.value)} stroke="#93a4b5" stroke-dasharray="4 4" stroke-width="1" />
			<text x={width - R - 4} y={y(ref.value) - 5} text-anchor="end" class="fill-muted text-[11px]">{ref.label}</text>
		{/if}
		{#each series as s}
			<path d={path(s.values)} fill="none" stroke={s.color} stroke-width="2" stroke-linejoin="round" />
			{#if xs.length <= 60}
				{#each s.values as v, i}
					{#if v !== null}<circle cx={x(i)} cy={y(v)} r="3" fill={s.color} stroke="#17212b" stroke-width="1.5" />{/if}
				{/each}
			{/if}
		{/each}
		{#each labels as l}<text x={l.x} y={l.y} class="fill-ink text-[11px]">{l.name}</text>{/each}
		<text x={L} y={H - 8} class="fill-muted text-[11px]">{xLabel} {xs[0]}</text>
		<text x={width - R} y={H - 8} text-anchor="end" class="fill-muted text-[11px]">{xLabel} {xs[xs.length - 1]}</text>
		{#if hover !== null}
			<line x1={x(hover)} x2={x(hover)} y1={T} y2={H - B} stroke="#5f7183" stroke-width="1" />
			{#each series as s}
				{#if s.values[hover] !== null}<circle cx={x(hover)} cy={y(s.values[hover]!)} r="4.5" fill={s.color} stroke="#17212b" stroke-width="2" />{/if}
			{/each}
		{/if}
	</svg>
	{#if hover !== null}
		<div class="pointer-events-none absolute top-8 rounded-md border border-line bg-raised px-2.5 py-1.5 text-xs text-ink shadow-lg"
			style="left:{Math.min(x(hover) + 10, width - 170)}px">
			<div class="mb-0.5 text-muted">{xLabel} {xs[hover]}</div>
			{#each series as s}{#if s.values[hover] !== null}<div class="flex items-center gap-1.5"><span class="size-2 rounded-full" style="background:{s.color}"></span>{s.name} <b class="ml-auto pl-3">{fmt(s.values[hover]!)}</b></div>{/if}{/each}
		</div>
	{/if}
</div>
