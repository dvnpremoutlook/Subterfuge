// Exact replays: the Go engine, compiled to WebAssembly (cmd/tidewasm), runs
// in a Web Worker (static/replay-worker.js) and re-plays a game from its order
// log one 0.1 h tick at a time. Ticks arrive as flat float32 records
// (frames.Floats in Go) and are kept here, so any moment of the game can be
// drawn instantly once it has been computed.
import type { Frame, FramePlayer, FramePort, FrameShip } from '$lib/types';

type Chunk = { start: number; data: Float32Array; offs: Uint32Array };
type Specs = NonNullable<Frame['specs']>;

export interface ReplayResult {
	winner: number;
	reason: string;
	hours: number;
	ore: number[];
	ports: number[];
	alive: boolean[];
}

export class Replay {
	/** Ticks computed so far. */
	ticks = 0;
	/** Game hour reached by the replay. */
	t = 0;
	done = false;
	result: ReplayResult | null = null;
	error: string | null = null;
	/** Called whenever new ticks, an error or the end arrive. */
	onupdate: () => void = () => {};

	private worker: Worker;
	private chunks: Chunk[] = [];
	private specs: [number, Specs | null][] = [];

	constructor(init: { seed: string; config: unknown; names: string[]; orders: unknown[]; until: number }) {
		this.worker = new Worker('/replay-worker.js');
		this.worker.onmessage = (e) => this.receive(e.data);
		this.worker.onerror = (e) => {
			this.error = e.message || 'the replay worker failed';
			this.onupdate();
		};
		this.worker.postMessage({
			type: 'load',
			seed: init.seed,
			config: JSON.stringify(init.config),
			names: JSON.stringify(init.names),
			orders: JSON.stringify(init.orders),
			until: init.until
		});
	}

	/** Adds orders recorded since (a live game) and replays up to `until`. */
	append(orders: unknown[], until: number) {
		this.worker.postMessage({ type: 'append', orders: JSON.stringify(orders), until });
	}

	destroy() {
		this.worker.terminate();
	}

	private receive(m: {
		type: string;
		error?: string;
		data?: ArrayBuffer;
		offs?: ArrayBuffer;
		specs?: string;
		t?: number;
		done?: boolean;
		result?: string | null;
	}) {
		if (m.type === 'error') {
			this.error = m.error ?? 'replay error';
		} else {
			const offs = new Uint32Array(m.offs!);
			if (offs.length) {
				this.chunks.push({ start: this.ticks, data: new Float32Array(m.data!), offs });
				this.ticks += offs.length;
			}
			for (const [tick, s] of JSON.parse(m.specs || '[]') as [number, Specs | null][]) this.specs.push([tick, s]);
			this.t = m.t ?? this.t;
			this.done = !!m.done;
			if (m.result) this.result = JSON.parse(m.result);
		}
		this.onupdate();
	}

	private chunkOf(k: number): Chunk | null {
		let lo = 0,
			hi = this.chunks.length - 1;
		while (lo <= hi) {
			const mid = (lo + hi) >> 1,
				c = this.chunks[mid];
			if (k < c.start) hi = mid - 1;
			else if (k >= c.start + c.offs.length) lo = mid + 1;
			else return c;
		}
		return null;
	}

	private specsAt(k: number): Specs | undefined {
		let lo = 0,
			hi = this.specs.length - 1,
			best = -1;
		while (lo <= hi) {
			const mid = (lo + hi) >> 1;
			if (this.specs[mid][0] <= k) {
				best = mid;
				lo = mid + 1;
			} else hi = mid - 1;
		}
		return best >= 0 ? (this.specs[best][1] ?? undefined) : undefined;
	}

	/** Tick k as a Frame (the format MapView draws), or null if not computed yet. */
	tick(k: number): Frame | null {
		const c = this.chunkOf(k);
		if (!c) return null;
		const d = c.data;
		let i = c.offs[k - c.start];
		const t = d[i++],
			np = d[i++],
			ns = d[i++],
			nl = d[i++];
		const players: FramePlayer[] = [];
		for (let j = 0; j < nl; j++, i += 4) players.push([d[i], d[i + 1], d[i + 2], d[i + 3]]);
		const ports: FramePort[] = [];
		for (let j = 0; j < np; j++, i += 5) ports.push([d[i], d[i + 1], d[i + 2], d[i + 3], d[i + 4]]);
		const ships: FrameShip[] = [];
		for (let j = 0; j < ns; j++, i += 10)
			ships.push([d[i], d[i + 1], d[i + 2], d[i + 3], d[i + 4], d[i + 5], d[i + 6], d[i + 7], d[i + 8], d[i + 9]]);
		return { t: Math.round(t * 10) / 10, ports, ships, players, specs: this.specsAt(k) };
	}

	/**
	 * The game at hour t: the tick at or before t, with ships moved smoothly
	 * toward where they are on the next tick (when both ticks are computed).
	 */
	frameAt(t: number, tickH: number, mapW: number, mapH: number): Frame | null {
		const x = Math.max(0, t / tickH);
		const k = Math.min(Math.floor(x + 1e-6), this.ticks - 1);
		const f = this.tick(k);
		if (!f) return null;
		const a = x - k;
		const next = a > 1e-3 && k + 1 < this.ticks ? this.tick(k + 1) : null;
		if (next) {
			const pos = new Map(next.ships.map((s) => [s[0], s]));
			for (const s of f.ships) {
				const n = pos.get(s[0]);
				if (!n) continue;
				let dx = n[2] - s[2],
					dy = n[3] - s[3];
				if (Math.abs(dx) > mapW / 2 || Math.abs(dy) > mapH / 2) continue; // wrapped across the edge
				s[2] += dx * a;
				s[3] += dy * a;
			}
		}
		return f;
	}
}
