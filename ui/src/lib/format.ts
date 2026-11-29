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

/** 1234 -> "1.2k", 3_400_000 -> "3.4M". */
export function compact(n: number | null | undefined): string {
	if (n == null) return '–';
	const a = Math.abs(n);
	if (a >= 1e9) return `${(n / 1e9).toFixed(1)}B`;
	if (a >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
	if (a >= 1e4) return `${Math.round(n / 1e3)}k`;
	if (a >= 1e3) return `${(n / 1e3).toFixed(1)}k`;
	return String(Math.round(n));
}

export const secs = (ms: number | null | undefined) => (ms == null ? '–' : ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(1)} s`);
