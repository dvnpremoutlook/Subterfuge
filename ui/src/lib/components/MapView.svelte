<script lang="ts">
	import type { Frame, MapInfo } from '$lib/types';
	import { DORMANT, seatColor, seatDashed } from '$lib/seats';
	import { iconImage, specName } from '$lib/icons';

	let { map, frame, names }: { map: MapInfo; frame: Frame | null; names: string[] } = $props();

	let wrap: HTMLDivElement;
	let canvas: HTMLCanvasElement;
	let width = $state(600);
	let tip = $state<{ x: number; y: number; html: string } | null>(null);
	let iconsLoaded = $state(0); // bumped as icon images arrive, to redraw
	const loaded = () => iconsLoaded++;

	const KIND = ['shipyard', 'reactor', 'rig'];
	const pad = 14;
	const scale = $derived((width - 2 * pad) / Math.max(map.w, map.h));
	const height = $derived(map.h * scale + 2 * pad);
	const px = (x: number) => pad + x * scale;
	const py = (y: number) => pad + y * scale;
	const esc = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
	const owner = (o: number) => esc(o < 0 ? 'dormant' : (names[o] ?? `P${o}`));

	function disp(ax: number, ay: number, bx: number, by: number): [number, number] {
		let dx = bx - ax,
			dy = by - ay;
		if (map.wrap) {
			dx = ((((dx + map.w / 2) % map.w) + map.w) % map.w) - map.w / 2;
			dy = ((((dy + map.h / 2) % map.h) + map.h) % map.h) - map.h / 2;
		}
		return [dx, dy];
	}

	function shape(ctx: CanvasRenderingContext2D, kind: number, x: number, y: number, r: number) {
		ctx.beginPath();
		if (kind === 0) ctx.roundRect(x - r, y - r, 2 * r, 2 * r, 2);
		else if (kind === 1) {
			for (let i = 0; i < 6; i++) {
				const a = Math.PI / 6 + (i * Math.PI) / 3;
				ctx[i ? 'lineTo' : 'moveTo'](x + r * 1.15 * Math.cos(a), y + r * 1.15 * Math.sin(a));
			}
			ctx.closePath();
		} else {
			ctx.moveTo(x, y - r * 1.3);
			ctx.lineTo(x + r * 1.1, y);
			ctx.lineTo(x, y + r * 1.3);
			ctx.lineTo(x - r * 1.1, y);
			ctx.closePath();
		}
	}

	function draw() {
		if (!canvas) return;
		const dpr = window.devicePixelRatio || 1;
		canvas.width = Math.round(width * dpr);
		canvas.height = Math.round(height * dpr);
		const ctx = canvas.getContext('2d')!;
		ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
		ctx.clearRect(0, 0, width, height);
		ctx.fillStyle = '#0c131a';
		ctx.fillRect(pad, pad, map.w * scale, map.h * scale);
		ctx.strokeStyle = '#1c2834';
		ctx.lineWidth = 1;
		for (let g = 0; g <= map.w; g += 20) {
			ctx.beginPath();
			ctx.moveTo(px(g), py(0));
			ctx.lineTo(px(g), py(map.h));
			ctx.moveTo(px(0), py(g));
			ctx.lineTo(px(map.w), py(g));
			ctx.stroke();
		}
		if (!frame) return;
		const r = Math.max(3.5, Math.min(7, scale * 1.4));
		// ship routes
		for (const s of frame.ships) {
			const [, o, x, y, , tp] = s;
			if (tp < 0 || !map.ports[tp]) continue;
			const [dx, dy] = disp(x, y, map.ports[tp][0], map.ports[tp][1]);
			ctx.strokeStyle = seatColor(o) + '55';
			ctx.setLineDash([3, 4]);
			ctx.beginPath();
			ctx.moveTo(px(x), py(y));
			ctx.lineTo(px(x + dx), py(y + dy));
			ctx.stroke();
		}
		ctx.setLineDash([]);
		// ports
		frame.ports.forEach((p, i) => {
			const [o, crew, , kind] = p;
			const [x, y] = map.ports[i];
			shape(ctx, kind, px(x), py(y), r);
			ctx.fillStyle = o < 0 ? '#0c131a' : seatColor(o);
			ctx.fill();
			ctx.lineWidth = 2;
			ctx.strokeStyle = o < 0 ? DORMANT : '#0c131a';
			if (seatDashed(o)) {
				ctx.setLineDash([2, 2]);
				ctx.strokeStyle = '#e6edf3';
			}
			ctx.stroke();
			ctx.setLineDash([]);
			if (crew > 0 && scale > 2.2) {
				ctx.fillStyle = '#93a4b5';
				ctx.font = '10px ui-sans-serif, system-ui';
				ctx.textAlign = 'center';
				ctx.fillText(String(crew), px(x), py(y) + r + 11);
			}
		});
		// specialists: up to three icons in a row above each port, in their
		// owner's colour; captives get the shackle overlay in the captor's colour
		if (frame.specs && scale > 1.6) {
			const sz = Math.max(10, Math.min(14, r * 2));
			for (const [id, list] of Object.entries(frame.specs)) {
				const pos = map.ports[Number(id)];
				if (!pos) continue;
				const holder = frame.ports[Number(id)]?.[0] ?? -1;
				const shown = list.slice(0, 3);
				const x0 = px(pos[0]) - (shown.length * (sz + 1)) / 2,
					y0 = py(pos[1]) - r - sz - 3;
				shown.forEach(([kind, owner, captive], j) => {
					const x = x0 + j * (sz + 1);
					ctx.fillStyle = '#0c131acc';
					ctx.fillRect(x - 0.5, y0 - 0.5, sz + 1, sz + 1);
					const img = iconImage(`specialists/${kind}`, seatColor(owner), loaded);
					if (img) ctx.drawImage(img, x, y0, sz, sz);
					if (captive) {
						const cap = iconImage('specialists/captive', seatColor(holder), loaded);
						if (cap) ctx.drawImage(cap, x, y0, sz, sz);
					}
				});
				if (list.length > 3) {
					ctx.fillStyle = '#e6edf3';
					ctx.font = '10px ui-sans-serif, system-ui';
					ctx.textAlign = 'left';
					ctx.fillText(`+${list.length - 3}`, x0 + 3 * (sz + 1) + 1, y0 + sz - 2);
				}
			}
		}
		// ships
		for (const s of frame.ships) {
			const [, o, x, y, crew, tp, , gift] = s;
			let ang = 0;
			if (tp >= 0 && map.ports[tp]) {
				const [dx, dy] = disp(x, y, map.ports[tp][0], map.ports[tp][1]);
				ang = Math.atan2(dy, dx);
			}
			const sz = 4 + Math.min(6, Math.sqrt(crew) * 0.8);
			ctx.save();
			ctx.translate(px(x), py(y));
			ctx.rotate(ang);
			ctx.beginPath();
			ctx.moveTo(sz, 0);
			ctx.lineTo(-sz * 0.7, sz * 0.6);
			ctx.lineTo(-sz * 0.7, -sz * 0.6);
			ctx.closePath();
			ctx.fillStyle = gift ? '#e6edf3' : seatColor(o);
			ctx.fill();
			ctx.lineWidth = 2;
			ctx.strokeStyle = gift ? seatColor(o) : '#0c131a';
			ctx.stroke();
			if (s[9] > 0) {
				// carrying specialists: a ring around the hull
				ctx.beginPath();
				ctx.arc(0, 0, sz + 2.5, 0, 2 * Math.PI);
				ctx.lineWidth = 1.5;
				ctx.strokeStyle = '#e6edf3aa';
				ctx.stroke();
			}
			ctx.restore();
		}
	}

	$effect(() => {
		// redraw when inputs change
		void frame;
		void width;
		void map;
		void iconsLoaded;
		draw();
	});

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (width = Math.max(240, e.contentRect.width)));
		ro.observe(wrap);
		return () => ro.disconnect();
	});

	function hover(ev: PointerEvent) {
		if (!frame) return;
		const rect = canvas.getBoundingClientRect();
		const mx = ev.clientX - rect.left,
			my = ev.clientY - rect.top;
		let best: { d: number; html: string } | null = null;
		const consider = (x: number, y: number, html: string) => {
			const d = Math.hypot(px(x) - mx, py(y) - my);
			if (d < 14 && (!best || d < best.d)) best = { d, html };
		};
		frame.ports.forEach((p, i) => {
			const [o, crew, shield, kind, on] = p;
			const specs = frame!.specs?.[String(i)] ?? [];
			const sp = specs.length
				? `<br>${specs.map(([k, so, cap]) => `${cap ? '⛓ ' : ''}${esc(specName(k))}${so !== o ? ` (${owner(so)})` : ''}`).join(', ')}`
				: '';
			consider(
				map.ports[i][0],
				map.ports[i][1],
				`<b>Port ${i}</b> · ${KIND[kind]}<br>${owner(o)} · ${crew} crew · shield ${shield}${on ? '' : ' (off)'}${sp}`
			);
		});
		for (const s of frame.ships) {
			const [id, o, x, y, crew, tp, ts, gift, eta, nspec] = s;
			const to = tp >= 0 ? `port ${tp}${eta >= 0 ? `, ETA ${eta.toFixed(1)} h` : ''}` : `chasing ship ${ts}`;
			consider(
				x,
				y,
				`<b>Ship ${id}</b>${gift ? ' · gift' : ''}<br>${owner(o)} · ${crew} crew${nspec ? ` · ${nspec} specialists` : ''}<br>→ ${to}`
			);
		}
		tip = best ? { x: mx, y: my, html: (best as { html: string }).html } : null;
	}
</script>

<div bind:this={wrap} class="relative w-full">
	<canvas
		bind:this={canvas}
		style="width:{width}px;height:{height}px"
		class="block rounded-md"
		onpointermove={hover}
		onpointerleave={() => (tip = null)}
		aria-label="Game map"
	></canvas>
	{#if tip}
		<div
			class="pointer-events-none absolute z-10 max-w-64 rounded-md border border-line bg-raised px-2.5 py-1.5 text-xs leading-relaxed text-ink shadow-lg"
			style="left:{Math.min(tip.x + 14, width - 200)}px;top:{tip.y + 14}px"
		>
			{@html tip.html}
		</div>
	{/if}
</div>
