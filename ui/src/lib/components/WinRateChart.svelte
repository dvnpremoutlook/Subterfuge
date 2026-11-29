<script lang="ts">
	// Rolling win rate over an agent's games: one series (no legend; the
	// heading names it), a dashed reference at the chance rate, crosshair hover.
	let { points, chance }: { points: { game: number; rate: number; n: number }[]; chance: number } = $props();

	let width = $state(600);
	let box: HTMLDivElement;
	let hover = $state<number | null>(null);
	const H = 220,
		L = 40,
		R = 12,
		T = 12,
		B = 28;
	const ymax = $derived(Math.max(0.5, ...points.map((p) => p.rate), chance) * 1.05);
	const x = (i: number) => L + (points.length <= 1 ? 0 : (i / (points.length - 1)) * (width - L - R));
	const y = (v: number) => T + (1 - v / ymax) * (H - T - B);
	const path = $derived(points.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(p.rate).toFixed(1)}`).join(''));
	const ticks = $derived([0, 0.25, 0.5, 0.75, 1].filter((t) => t <= ymax));

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (width = Math.max(260, e.contentRect.width)));
		ro.observe(box);
		return () => ro.disconnect();
	});

	function move(ev: PointerEvent) {
		const r = (ev.currentTarget as SVGElement).getBoundingClientRect();
		const mx = ev.clientX - r.left;
		if (points.length < 2) return (hover = points.length ? 0 : null);
		hover = Math.max(0, Math.min(points.length - 1, Math.round(((mx - L) / (width - L - R)) * (points.length - 1))));
	}
</script>

<div bind:this={box} class="relative w-full">
	{#if points.length === 0}
		<p class="py-8 text-center text-sm text-muted">No finished games yet.</p>
	{:else}
		<svg {width} height={H} role="img" aria-label="Rolling win rate" onpointermove={move} onpointerleave={() => (hover = null)}>
			{#each ticks as t}
				<line x1={L} x2={width - R} y1={y(t)} y2={y(t)} stroke="#2a3846" stroke-width="1" />
				<text x={L - 6} y={y(t) + 4} text-anchor="end" class="fill-muted text-[11px]">{Math.round(t * 100)}%</text>
			{/each}
			<line x1={L} x2={width - R} y1={y(chance)} y2={y(chance)} stroke="#93a4b5" stroke-dasharray="4 4" stroke-width="1" />
			<text x={width - R} y={y(chance) - 5} text-anchor="end" class="fill-muted text-[11px]">chance {Math.round(chance * 100)}%</text>
			<path d={path} fill="none" stroke="#338ced" stroke-width="2" stroke-linejoin="round" />
			<text x={L} y={H - 8} class="fill-muted text-[11px]">game {points[0].game}</text>
			<text x={width - R} y={H - 8} text-anchor="end" class="fill-muted text-[11px]">game {points[points.length - 1].game}</text>
			{#if hover !== null}
				<line x1={x(hover)} x2={x(hover)} y1={T} y2={H - B} stroke="#5f7183" stroke-width="1" />
				<circle cx={x(hover)} cy={y(points[hover].rate)} r="4.5" fill="#338ced" stroke="#17212b" stroke-width="2" />
			{/if}
		</svg>
		{#if hover !== null}
			<div
				class="pointer-events-none absolute top-2 rounded-md border border-line bg-raised px-2.5 py-1.5 text-xs text-ink shadow-lg"
				style="left:{Math.min(x(hover) + 10, width - 170)}px"
			>
				Up to game #{points[hover].game}<br /><b>{(points[hover].rate * 100).toFixed(1)}%</b> of last {points[hover].n} games
			</div>
		{/if}
	{/if}
</div>
