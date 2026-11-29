export function clock(h: number): string {
	const d = Math.floor(h / 24);
	const r = h - d * 24;
	const hh = Math.floor(r);
	const mm = Math.floor((r - hh) * 60);
	return `D${d} ${String(hh).padStart(2, '0')}:${String(mm).padStart(2, '0')}`;
}

export function ago(iso: string | null): string {
	if (!iso) return '';
	const s = (Date.now() - new Date(iso).getTime()) / 1000;
	if (s < 60) return `${Math.max(0, Math.round(s))}s ago`;
	if (s < 3600) return `${Math.round(s / 60)}m ago`;
	if (s < 86400) return `${Math.round(s / 3600)}h ago`;
	return `${Math.round(s / 86400)}d ago`;
}

export function duration(a: string | null, b: string | null): string {
	if (!a) return '';
	const s = ((b ? new Date(b).getTime() : Date.now()) - new Date(a).getTime()) / 1000;
	if (s < 60) return `${s.toFixed(1)}s`;
	if (s < 3600) return `${Math.round(s / 60)}m`;
	return `${(s / 3600).toFixed(1)}h`;
}

export const pct = (x: number | null | undefined, digits = 0) =>
	x == null || Number.isNaN(x) ? '–' : `${(x * 100).toFixed(digits)}%`;
