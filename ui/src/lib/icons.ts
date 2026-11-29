// Game icons (static/art, briefed in docs/ART.md): single-colour SVGs drawn
// in currentColor, so one file serves every seat colour. Loaded once per page.
import { browser } from '$app/environment';

const text = new Map<string, Promise<string>>();
const images = new Map<string, HTMLImageElement>();

// static/art/manifest.json lists the icons that exist (scripts/art-manifest.sh),
// so optional art that hasn't been drawn yet is never requested.
let manifest: Promise<Set<string> | null> | null = null;
function available(path: string): Promise<boolean> {
	manifest ??= fetch('/art/manifest.json')
		.then((r) => (r.ok ? r.json() : null))
		.then((l: string[] | null) => (l ? new Set(l) : null))
		.catch(() => null);
	return manifest.then((m) => !m || m.has(path));
}

/** The SVG source of an icon, e.g. "specialists/gunner" ("" if missing). */
export function iconSvg(path: string): Promise<string> {
	let p = text.get(path);
	if (!p) {
		p = browser
			? available(path).then((ok) => (ok ? fetch(`/art/${path}.svg`) : null))
					.then((r) => (r?.ok ? r.text() : ''))
					.then((s) => (s.includes('<svg') ? s : ''))
					.catch(() => '')
			: Promise.resolve('');
		text.set(path, p);
	}
	return p;
}

/**
 * An icon as an image in one colour, for drawing on a canvas. Returns null
 * until it has loaded; onload is called once it has (to redraw).
 */
export function iconImage(path: string, color: string, onload: () => void): HTMLImageElement | null {
	const key = `${path}|${color}`;
	const img = images.get(key);
	if (img) return img.complete && img.naturalWidth ? img : null;
	const el = new Image();
	images.set(key, el);
	iconSvg(path).then((svg) => {
		if (!svg) return;
		el.onload = onload;
		el.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg.replaceAll('currentColor', color));
	});
	return null;
}

/** Specialist kind ("boom_keeper") as a name ("Boom Keeper"). */
export const specName = (kind: string) => kind.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase());
