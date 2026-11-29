<script lang="ts">
	// The game map on a canvas. Layers, bottom to top: sea, territory, fog
	// (when seeing as one player), pact lines, ship routes, ports, specialists,
	// ships, event effects, chat bubbles. Wheel or the buttons zoom, drag pans.
	import type { Frame, GameEvent, MapInfo, Message } from '$lib/types';
	import { DORMANT, seatColor, seatDashed } from '$lib/seats';
	import { iconImage, specName } from '$lib/icons';
	import { dist, vision, type Vision } from '$lib/fog';
	import Icon from '$lib/components/Icon.svelte';
	import { untrack } from 'svelte';

	type Layers = { territory: boolean; diplomacy: boolean; effects: boolean };
	let {
		map,
		frame,
		names,
		viewer = -1,
		follow = -1,
		layers = { territory: true, diplomacy: true, effects: true },
		events = [],
		messages = [],
		pactPairs = [],
		fxHours = 2,
		sonarRadius = 25
	}: {
		map: MapInfo;
		frame: Frame | null;
		names: string[];
		/** Seat whose fog of war to show (-1 = everything). */
		viewer?: number;
		/** Seat to keep centred (-1 = free camera). */
		follow?: number;
		layers?: Layers;
		/** Recent events (the page passes those in the effect window). */
		events?: GameEvent[];
		messages?: Message[];
		/** Active pacts at this moment: [a, b]. */
		pactPairs?: [number, number][];
		/** How long effects and bubbles last, in game hours. */
		fxHours?: number;
		sonarRadius?: number;
	} = $props();

	let wrap: HTMLDivElement;
	let canvas: HTMLCanvasElement;
	let width = $state(600);
	let tip = $state<{ x: number; y: number; html: string } | null>(null);
	let iconsLoaded = $state(0);
	const loaded = () => iconsLoaded++;

	// camera: zoom factor and the map point at the centre of the view
	let zoom = $state(1);
	let cx = $state(0);
	let cy = $state(0);
	$effect(() => {
		void map;
		cx = map.w / 2;
		cy = map.h / 2;
		zoom = 1;
	});

	const KIND = ['shipyard', 'reactor', 'rig'];
	const pad = 14;
	const base = $derived((width - 2 * pad) / Math.max(map.w, map.h));
	const scale = $derived(base * zoom);
	const height = $derived(map.h * base + 2 * pad);
	const px = (x: number) => width / 2 + (x - cx) * scale;
	const py = (y: number) => height / 2 + (y - cy) * scale;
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

	/** Where a player's Commodore is (their capital), else their first port. */
	function capital(f: Frame, p: number): [number, number] | null {
		for (const [key, list] of Object.entries(f.specs ?? {})) {
			if (!list.some(([k, o, cap]) => k === 'commodore' && o === p && !cap)) continue;
			if (key.startsWith('s')) {
				const s = f.ships.find((s) => s[0] === Number(key.slice(1)));
				if (s) return [s[2], s[3]];
			} else if (map.ports[Number(key)]) return map.ports[Number(key)];
		}
		const i = f.ports.findIndex((q) => q[0] === p);
		return i >= 0 ? map.ports[i] : null;
	}

	// follow a player: keep their capital centred
	$effect(() => {
		if (follow < 0 || !frame) return;
		const c = capital(frame, follow);
		if (c) {
			// compute the clamped centre first and write each value once, without
			// reading the camera state here (that would make this effect loop)
			untrack(() => {
				const z = Math.max(2, zoom);
				const [x, y] = clamped(c[0], c[1], z);
				if (zoom !== z) zoom = z;
				if (cx !== x) cx = x;
				if (cy !== y) cy = y;
			});
		}
	});

	// territory: each cell coloured by the nearest owned port within reach,
	// cached until ownership changes
	let terr: HTMLCanvasElement | null = null;
	let terrKey = '';
	function territory(f: Frame): HTMLCanvasElement | null {
		const key = f.ports.map((p) => p[0]).join(',');
		if (key === terrKey && terr) return terr;
		const N = 96,
			reach = 16;
		const c = terr ?? document.createElement('canvas');
		c.width = N;
		c.height = Math.round((N * map.h) / map.w);
		const g = c.getContext('2d')!;
		const img = g.createImageData(c.width, c.height);
		const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
		const owned = f.ports.map((p, i) => [p[0], map.ports[i][0], map.ports[i][1]] as const).filter((q) => q[0] >= 0);
		for (let yy = 0; yy < c.height; yy++)
			for (let xx = 0; xx < c.width; xx++) {
				const x = ((xx + 0.5) / c.width) * map.w,
					y = ((yy + 0.5) / c.height) * map.h;
				let best = -1,
					bd = reach;
				for (const [o, ox, oy] of owned) {
					const d = dist(map, x, y, ox, oy);
					if (d < bd) {
						bd = d;
						best = o;
					}
				}
				if (best < 0) continue;
				const [r, gg, b] = rgb(seatColor(best));
				const k = (yy * c.width + xx) * 4;
				img.data[k] = r;
				img.data[k + 1] = gg;
				img.data[k + 2] = b;
				img.data[k + 3] = Math.round(46 * (1 - bd / reach) + 10);
			}
		g.putImageData(img, 0, 0);
		terr = c;
		terrKey = key;
		return c;
	}

	// ore gains, shown as "+n" above the player's capital
	let lastOre: { t: number; ore: number[] } | null = null;
	let oreFx: { p: number; n: number; t: number }[] = [];
	function trackOre(f: Frame) {
		const ore = f.players.map((p) => p[0]);
		if (lastOre && f.t > lastOre.t && f.t - lastOre.t < 6) {
			ore.forEach((v, p) => {
				const n = Math.round(v - (lastOre!.ore[p] ?? v));
				if (n >= 1) oreFx.push({ p, n, t: f.t });
			});
		} else if (lastOre && f.t < lastOre.t) oreFx = []; // scrubbed back
		oreFx = oreFx.filter((e) => f.t - e.t <= fxHours && e.t <= f.t);
		lastOre = { t: f.t, ore };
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
		ctx.save();
		ctx.beginPath();
		ctx.rect(pad, pad, width - 2 * pad, height - 2 * pad);
		ctx.clip();
		ctx.fillStyle = '#0c131a';
		ctx.fillRect(0, 0, width, height);
		ctx.strokeStyle = '#1c2834';
		ctx.lineWidth = 1;
		for (let g = 0; g <= Math.max(map.w, map.h); g += 20) {
			ctx.beginPath();
			ctx.moveTo(px(g), py(0));
			ctx.lineTo(px(g), py(map.h));
			ctx.moveTo(px(0), py(g));
			ctx.lineTo(px(map.w), py(g));
			ctx.stroke();
		}
		if (!frame) return ctx.restore();
		const f = frame;
		trackOre(f);
		const r = Math.max(3.5, Math.min(9, scale * 1.4));
		const v: Vision | null = viewer >= 0 ? vision(map, f, viewer, sonarRadius) : null;
		const age = (t: number) => (f.t - t) / Math.max(0.1, fxHours); // 0 new .. 1 gone

		// territory
		if (layers.territory) {
			const tc = territory(f);
			if (tc) {
				ctx.imageSmoothingEnabled = true;
				ctx.drawImage(tc, px(0), py(0), map.w * scale, map.h * scale);
			}
		}

		// fog: darken everything outside the viewer's sonar, ring the sonar
		if (v) {
			const fog = document.createElement('canvas');
			fog.width = canvas.width;
			fog.height = canvas.height;
			const fg = fog.getContext('2d')!;
			fg.setTransform(dpr, 0, 0, dpr, 0, 0);
			fg.fillStyle = 'rgba(5, 9, 13, 0.72)';
			fg.fillRect(0, 0, width, height);
			fg.globalCompositeOperation = 'destination-out';
			for (const [x, y, rad] of v.circles) {
				fg.beginPath();
				fg.arc(px(x), py(y), rad * scale, 0, 2 * Math.PI);
				fg.fill();
			}
			ctx.save();
			ctx.setTransform(1, 0, 0, 1, 0, 0);
			ctx.drawImage(fog, 0, 0);
			ctx.restore();
			ctx.strokeStyle = seatColor(viewer) + '55';
			ctx.lineWidth = 1;
			for (const [x, y, rad] of v.circles) {
				ctx.beginPath();
				ctx.arc(px(x), py(y), rad * scale, 0, 2 * Math.PI);
				ctx.stroke();
			}
		}

		// diplomacy: a line between partners' capitals
		if (layers.diplomacy) {
			for (const [a, b] of pactPairs) {
				const ca = capital(f, a),
					cb = capital(f, b);
				if (!ca || !cb) continue;
				const [dx, dy] = disp(ca[0], ca[1], cb[0], cb[1]);
				const g = ctx.createLinearGradient(px(ca[0]), py(ca[1]), px(ca[0] + dx), py(ca[1] + dy));
				g.addColorStop(0, seatColor(a) + 'aa');
				g.addColorStop(1, seatColor(b) + 'aa');
				ctx.strokeStyle = g;
				ctx.lineWidth = 2;
				ctx.setLineDash([6, 4]);
				ctx.beginPath();
				ctx.moveTo(px(ca[0]), py(ca[1]));
				ctx.lineTo(px(ca[0] + dx), py(ca[1] + dy));
				ctx.stroke();
				ctx.setLineDash([]);
			}
		}

		const shipShown = (s: Frame['ships'][number]) => !v || v.shipVisible(s);
		// ship routes
		for (const s of f.ships) {
			const [, o, x, y, , tp] = s;
			if (tp < 0 || !map.ports[tp] || !shipShown(s)) continue;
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
		f.ports.forEach((p, i) => {
			const [o, crew, , kind] = p;
			const [x, y] = map.ports[i];
			const seen = !v || o === viewer || v.seePoint(x, y);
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
			if (crew > 0 && seen && scale > 2.2) {
				ctx.fillStyle = '#93a4b5';
				ctx.font = '10px ui-sans-serif, system-ui';
				ctx.textAlign = 'center';
				ctx.fillText(String(crew), px(x), py(y) + r + 11);
			}
		});

		// specialists above their port; the Commodore's port gets a gold ring
		if (f.specs && scale > 1.6) {
			const sz = Math.max(10, Math.min(16, r * 2));
			for (const [id, all] of Object.entries(f.specs)) {
				if (id.startsWith('s')) continue;
				const pos = map.ports[Number(id)];
				if (!pos) continue;
				const holder = f.ports[Number(id)]?.[0] ?? -1;
				const seen = !v || holder === viewer || v.seePoint(pos[0], pos[1]);
				const list = v ? v.specsVisible(all, holder, seen) : all;
				if (list.some(([k, , cap]) => k === 'commodore' && !cap)) {
					ctx.beginPath();
					ctx.arc(px(pos[0]), py(pos[1]), r + 4, 0, 2 * Math.PI);
					ctx.strokeStyle = '#f2c14e';
					ctx.lineWidth = 2;
					ctx.stroke();
					const crown = iconImage('ui/crown', '#f2c14e', loaded); // optional art
					if (crown) ctx.drawImage(crown, px(pos[0]) + r - 2, py(pos[1]) + r - 2, 12, 12);
				}
				const shown = list.slice(0, 3);
				const x0 = px(pos[0]) - (shown.length * (sz + 1)) / 2,
					y0 = py(pos[1]) - r - sz - 4;
				shown.forEach(([kind, ow, captive], j) => {
					const x = x0 + j * (sz + 1);
					ctx.fillStyle = '#0c131acc';
					ctx.fillRect(x - 0.5, y0 - 0.5, sz + 1, sz + 1);
					const img = iconImage(`specialists/${kind}`, seatColor(ow), loaded);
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
		for (const s of f.ships) {
			if (!shipShown(s)) continue;
			const [, o, x, y, crew, tp, , gift] = s;
			let ang = 0;
			if (tp >= 0 && map.ports[tp]) {
				const [dx, dy] = disp(x, y, map.ports[tp][0], map.ports[tp][1]);
				ang = Math.atan2(dy, dx);
			}
			const sz = (4 + Math.min(6, Math.sqrt(crew) * 0.8)) * Math.min(1.6, Math.sqrt(zoom));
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
			if (s[9] > 0 && (!v || o === viewer || v.signal)) {
				ctx.beginPath();
				ctx.arc(0, 0, sz + 2.5, 0, 2 * Math.PI);
				ctx.lineWidth = 1.5;
				ctx.strokeStyle = '#e6edf3aa';
				ctx.stroke();
			}
			ctx.restore();
		}

		// event effects, timed in game hours so they follow scrubbing
		if (layers.effects) {
			const seenAt = (x: number, y: number) => !v || v.seePoint(x, y);
			for (const e of events) {
				const a = age(e.t);
				if (a < 0 || a > 1) continue;
				const d = e.data as Record<string, number | string>;
				const port = typeof d.port === 'number' ? map.ports[d.port] : null;
				const fade = 1 - a;
				ctx.globalAlpha = fade;
				if (e.type === 'capture' && port && seenAt(port[0], port[1])) {
					ctx.strokeStyle = seatColor(Number(d.to));
					ctx.lineWidth = 3;
					ctx.beginPath();
					ctx.arc(px(port[0]), py(port[1]), r + 4 + a * 26, 0, 2 * Math.PI);
					ctx.stroke();
				} else if ((e.type === 'combat' && port) || e.type === 'ship_combat') {
					const x = port ? port[0] : Number(d.x),
						y = port ? port[1] : Number(d.y);
					if (!Number.isFinite(x) || !seenAt(x, y)) continue;
					ctx.strokeStyle = '#ffd27a';
					ctx.lineWidth = 2;
					for (let k = 0; k < 8; k++) {
						const ang = (k * Math.PI) / 4 + 0.3;
						const r0 = r + 2 + a * 8,
							r1 = r0 + 6 * fade;
						ctx.beginPath();
						ctx.moveTo(px(x) + r0 * Math.cos(ang), py(y) + r0 * Math.sin(ang));
						ctx.lineTo(px(x) + r1 * Math.cos(ang), py(y) + r1 * Math.sin(ang));
						ctx.stroke();
					}
				} else if (e.type === 'rig_lost' && port && seenAt(port[0], port[1])) {
					ctx.strokeStyle = '#eb6263';
					ctx.lineWidth = 2;
					ctx.beginPath();
					ctx.arc(px(port[0]), py(port[1]), r + 3 + a * 14, 0, 2 * Math.PI);
					ctx.stroke();
				} else if ((e.type === 'build_rig' || e.type === 'hire') && port && (!v || Number(d.player) === viewer)) {
					const icon = e.type === 'hire' ? `specialists/${d.kind}` : 'ports/rig';
					const img = iconImage(icon, seatColor(Number(d.player)), loaded);
					const sz = 16;
					const y = py(port[1]) - r - 22 - a * 18;
					ctx.fillStyle = '#0c131add';
					ctx.beginPath();
					ctx.arc(px(port[0]), y + sz / 2, sz / 2 + 4, 0, 2 * Math.PI);
					ctx.fill();
					if (img) ctx.drawImage(img, px(port[0]) - sz / 2, y, sz, sz);
				} else if (e.type === 'pact_broken' && layers.diplomacy) {
					const ca = capital(f, Number(d.by)),
						cb = capital(f, Number(d.against));
					if (!ca || !cb) continue;
					const [dx, dy] = disp(ca[0], ca[1], cb[0], cb[1]);
					const mx = px(ca[0] + dx / 2),
						my = py(ca[1] + dy / 2);
					ctx.strokeStyle = '#eb6263';
					ctx.lineWidth = 3;
					ctx.beginPath();
					ctx.moveTo(px(ca[0]), py(ca[1]));
					ctx.lineTo(px(ca[0] + dx), py(ca[1] + dy));
					ctx.stroke();
					const img = iconImage('ui/pact_broken', '#eb6263', loaded);
					ctx.fillStyle = '#0c131a';
					ctx.beginPath();
					ctx.arc(mx, my, 12, 0, 2 * Math.PI);
					ctx.fill();
					if (img) ctx.drawImage(img, mx - 9, my - 9, 18, 18);
				}
			}
			ctx.globalAlpha = 1;
			// ore income above capitals
			for (const e of oreFx) {
				if (v && e.p !== viewer) continue;
				const a = age(e.t);
				const c = capital(f, e.p);
				if (!c || a < 0 || a > 1) continue;
				ctx.globalAlpha = 1 - a;
				ctx.fillStyle = '#f2c14e';
				ctx.font = 'bold 11px ui-sans-serif, system-ui';
				ctx.textAlign = 'center';
				ctx.fillText(`+${e.n} ore`, px(c[0]), py(c[1]) + r + 24 - a * 14);
			}
			ctx.globalAlpha = 1;
		}

		// chat bubbles: each sender's latest message near their capital
		if (layers.diplomacy && messages.length) {
			const latest = new Map<number, Message>();
			for (const m of messages) if (m.kind === 'text' && m.text && f.t - m.t <= fxHours && m.t <= f.t) latest.set(m.sender, m);
			ctx.font = '11px ui-sans-serif, system-ui';
			for (const m of latest.values()) {
				if (v && m.sender !== viewer && m.recipient !== viewer && m.recipient !== -1) continue;
				const c = capital(f, m.sender);
				if (!c) continue;
				const txt = m.text.length > 46 ? m.text.slice(0, 45) + '…' : m.text;
				const w = ctx.measureText(txt).width + 12;
				const x = Math.min(Math.max(px(c[0]) - w / 2, pad + 2), width - pad - w - 2),
					y = py(c[1]) - r - 46;
				ctx.globalAlpha = Math.max(0.35, 1 - age(m.t));
				ctx.fillStyle = '#1e2a36ee';
				ctx.strokeStyle = seatColor(m.sender);
				ctx.lineWidth = 1.5;
				ctx.beginPath();
				ctx.roundRect(x, y, w, 18, 6);
				ctx.fill();
				ctx.stroke();
				ctx.fillStyle = '#e6edf3';
				ctx.textAlign = 'left';
				ctx.fillText(txt, x + 6, y + 13);
			}
			ctx.globalAlpha = 1;
		}
		ctx.restore();
	}

	$effect(() => {
		void frame;
		void width;
		void map;
		void iconsLoaded;
		void zoom;
		void cx;
		void cy;
		void viewer;
		void layers.territory;
		void layers.diplomacy;
		void layers.effects;
		void events;
		void messages;
		void pactPairs;
		draw();
	});

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (width = Math.max(240, e.contentRect.width)));
		ro.observe(wrap);
		return () => ro.disconnect();
	});

	// camera controls
	function zoomAt(f: number, sx = width / 2, sy = height / 2) {
		const nz = Math.max(1, Math.min(8, zoom * f));
		const mx = cx + (sx - width / 2) / scale,
			my = cy + (sy - height / 2) / scale;
		zoom = nz;
		const s2 = base * nz;
		cx = mx - (sx - width / 2) / s2;
		cy = my - (sy - height / 2) / s2;
		clampView();
	}
	/** The nearest centre at zoom z that keeps the view inside the map. */
	function clamped(x: number, y: number, z: number): [number, number] {
		if (z <= 1) return [map.w / 2, map.h / 2];
		const sc = base * z;
		const hw = (width - 2 * pad) / 2 / sc,
			hh = (height - 2 * pad) / 2 / sc;
		return [Math.max(hw, Math.min(map.w - hw, x)), Math.max(hh, Math.min(map.h - hh, y))];
	}
	function clampView() {
		[cx, cy] = clamped(cx, cy, zoom);
	}
	function wheel(ev: WheelEvent) {
		ev.preventDefault();
		const rect = canvas.getBoundingClientRect();
		zoomAt(ev.deltaY < 0 ? 1.25 : 0.8, ev.clientX - rect.left, ev.clientY - rect.top);
	}
	let drag = $state<{ x: number; y: number; cx: number; cy: number } | null>(null);
	function down(ev: PointerEvent) {
		if (zoom <= 1 || follow >= 0) return;
		drag = { x: ev.clientX, y: ev.clientY, cx, cy };
		canvas.setPointerCapture(ev.pointerId);
	}
	function up() {
		drag = null;
	}

	function hover(ev: PointerEvent) {
		if (drag) {
			cx = drag.cx - (ev.clientX - drag.x) / scale;
			cy = drag.cy - (ev.clientY - drag.y) / scale;
			clampView();
			tip = null;
			return;
		}
		if (!frame) return;
		const f = frame;
		const v = viewer >= 0 ? vision(map, f, viewer, sonarRadius) : null;
		const rect = canvas.getBoundingClientRect();
		const mx = ev.clientX - rect.left,
			my = ev.clientY - rect.top;
		let best: { d: number; html: string } | null = null;
		const consider = (x: number, y: number, html: string) => {
			const d = Math.hypot(px(x) - mx, py(y) - my);
			if (d < 14 && (!best || d < best.d)) best = { d, html };
		};
		f.ports.forEach((p, i) => {
			const [o, crew, shield, kind, on] = p;
			const [x, y] = map.ports[i];
			const seen = !v || o === viewer || v.seePoint(x, y);
			const all = f.specs?.[String(i)] ?? [];
			const specs = v ? v.specsVisible(all, o, seen) : all;
			const sp = specs.length
				? `<br>${specs.map(([k, so, cap]) => `${cap ? '⛓ ' : ''}${esc(specName(k))}${so !== o ? ` (${owner(so)})` : ''}`).join(', ')}`
				: '';
			const detail = seen ? `${crew} crew · shield ${shield}${on ? '' : ' (off)'}` : 'out of sonar range';
			consider(x, y, `<b>Port ${i}</b> · ${KIND[kind]}<br>${owner(o)} · ${detail}${sp}`);
		});
		for (const s of f.ships) {
			if (v && !v.shipVisible(s)) continue;
			const [id, o, x, y, crew, tp, ts, gift, eta, nspec] = s;
			const to = tp >= 0 ? `port ${tp}${eta >= 0 ? `, ETA ${eta.toFixed(1)} h` : ''}` : `chasing ship ${ts}`;
			const sp = f.specs?.[`s${id}`];
			const specs = sp && (!v || o === viewer || v.signal) ? `<br>${sp.map(([k]) => esc(specName(k))).join(', ')}` : nspec && !v ? ` · ${nspec} specialists` : '';
			consider(x, y, `<b>Ship ${id}</b>${gift ? ' · gift' : ''}<br>${owner(o)} · ${crew} crew<br>→ ${to}${specs}`);
		}
		tip = best ? { x: mx, y: my, html: (best as { html: string }).html } : null;
	}
</script>

<div bind:this={wrap} class="relative w-full">
	<canvas
		bind:this={canvas}
		style="width:{width}px;height:{height}px;cursor:{zoom > 1 && follow < 0 ? (drag ? 'grabbing' : 'grab') : 'default'}"
		class="block touch-none rounded-md"
		onpointermove={hover}
		onpointerdown={down}
		onpointerup={up}
		onpointerleave={() => (tip = null)}
		onwheel={wheel}
		aria-label="Game map"
	></canvas>
	<div class="absolute top-4 right-4 flex flex-col gap-1">
		{#each [['ui/zoom_in', '+', 'Zoom in', () => zoomAt(1.5)], ['ui/zoom_out', '−', 'Zoom out', () => zoomAt(1 / 1.5)], ['ui/fit', '⤢', 'Show the whole map', () => ((zoom = 1), clampView())]] as [icon, txt, label, act]}
			<button class="btn size-8 justify-center p-0" onclick={act as () => void} aria-label={label as string} title={label as string}>
				<span class="grid place-items-center [&>span+span]:hidden"><Icon path={icon as string} size={16} /><span>{txt}</span></span>
			</button>
		{/each}
	</div>
	{#if tip}
		<div
			class="pointer-events-none absolute z-10 max-w-64 rounded-md border border-line bg-raised px-2.5 py-1.5 text-xs leading-relaxed text-ink shadow-lg"
			style="left:{Math.min(tip.x + 14, width - 200)}px;top:{tip.y + 14}px"
		>
			{@html tip.html}
		</div>
	{/if}
</div>
