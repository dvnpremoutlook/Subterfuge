// What one player can see in a frame: the engine's fog of war (R-FOG-1 in
// spec/rules.md, engine/observation.go) mirrored for the viewer's "see as"
// mode. Sonar is sonar_radius from each port the player owns, +15 at a port
// with its Lookout, +5 at all its ports with a Signalman anywhere; a ship
// carrying a Smoke Runner is seen only within 8 units of a port.
import type { Frame, MapInfo } from '$lib/types';

const LOOKOUT = 15,
	SIGNALMAN = 5,
	SMOKE = 8;

type Spec = [string, number, number]; // kind, owner, captive

export interface Vision {
	/** Sonar circles [x, y, radius] of the player's ports. */
	circles: [number, number, number][];
	seePoint(x: number, y: number, within?: number): boolean;
	shipVisible(ship: Frame['ships'][number]): boolean;
	/** Which of a port's (or ship's) specialists the player sees. */
	specsVisible(list: Spec[], holder: number, visible: boolean): Spec[];
	signal: boolean;
}

export function dist(map: MapInfo, ax: number, ay: number, bx: number, by: number) {
	let dx = Math.abs(ax - bx),
		dy = Math.abs(ay - by);
	if (map.wrap) {
		dx = Math.min(dx, map.w - dx);
		dy = Math.min(dy, map.h - dy);
	}
	return Math.hypot(dx, dy);
}

const has = (list: Spec[] | undefined, owner: number, kind: string) =>
	!!list?.some(([k, o, cap]) => k === kind && o === owner && !cap);

export function vision(map: MapInfo, frame: Frame, p: number, sonarRadius: number): Vision {
	const specs = frame.specs ?? {};
	// Signalman anywhere the player holds it free: its ports and its ships
	let signal = false;
	for (const [key, list] of Object.entries(specs)) {
		const owner = key.startsWith('s')
			? (frame.ships.find((s) => s[0] === Number(key.slice(1)))?.[1] ?? -1)
			: (frame.ports[Number(key)]?.[0] ?? -1);
		if (owner === p && has(list, p, 'signalman')) signal = true;
	}
	const circles: [number, number, number][] = [];
	frame.ports.forEach((port, i) => {
		if (port[0] !== p) return;
		let r = sonarRadius;
		if (has(specs[String(i)], p, 'lookout')) r += LOOKOUT;
		if (signal) r += SIGNALMAN;
		circles.push([map.ports[i][0], map.ports[i][1], r]);
	});
	const seePoint = (x: number, y: number, within = 0) =>
		circles.some(([cx, cy, r]) => dist(map, x, y, cx, cy) <= (within > 0 ? Math.min(r, within) : r));
	return {
		circles,
		signal,
		seePoint,
		shipVisible: (s) => s[1] === p || seePoint(s[2], s[3], has(specs[`s${s[0]}`], s[1], 'smoke_runner') ? SMOKE : 0),
		specsVisible: (list, holder, visible) => {
			if (holder === p) return list;
			if (!visible) return [];
			return signal ? list.filter((s) => !s[2]) : list.filter((s) => s[1] === p);
		}
	};
}
