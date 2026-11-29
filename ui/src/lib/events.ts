import type { GameEvent } from './types';

const esc = (s: unknown) => String(s ?? '').replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

/** One-line HTML description of an engine event; names come from seat names. */
export function eventText(e: GameEvent, name: (seat: number) => string): string {
	const d = e.data as Record<string, any>;
	const n = (p: unknown) => esc(typeof p === 'number' ? name(p) : '?');
	switch (e.type) {
		case 'combat':
			return `Battle at port ${d.port}: ${n(d.attacker)} (${d.att}) vs ${n(d.defender)} (${d.dfn}) — ${n(d.winner)} wins`;
		case 'ship_combat':
			return `Ships clashed: ${n(d.a)} (${d.a_crew}) vs ${n(d.b)} (${d.b_crew}) — ${d.winner < 0 ? 'both sank' : n(d.winner) + ' wins'}`;
		case 'capture':
			return `${n(d.to)} took ${esc(d.kind)} ${d.port}${d.from >= 0 ? ' from ' + n(d.from) : ''}`;
		case 'gift':
			return `${n(d.from)} gifted ${d.crew} crew to ${n(d.to)}`;
		case 'gift_taken':
			return `A gift ship was seized by ${n(d.to)}`;
		case 'build_rig':
			return `${n(d.player)} built a rig at port ${d.port}`;
		case 'rig_lost':
			return `${n(d.player)} lost a rig and ${d.ore_lost} ore`;
		case 'hire':
			return `${n(d.player)} hired a <b>${esc(String(d.kind).replace(/_/g, ' '))}</b>`;
		case 'offer':
			return `${n(d.player)} got hire offers`;
		case 'escape':
			return `${d.count} of ${n(d.player)}'s specialists escaped port ${d.port}`;
		case 'back':
			return `${n(d.player)} is now backing ${n(d.target)}`;
		case 'eliminated':
			return `<b>${n(d.player)} was eliminated</b> (${esc(d.why)})`;
		case 'game_over':
			return `<b>Game over: ${d.winner >= 0 ? n(d.winner) + ' wins' : 'no winner'} (${esc(d.reason)})</b>`;
		case 'message':
			return `${n(d.from)} → ${d.to < 0 ? 'everyone' : n(d.to)}: ${esc(d.kind)}`;
		case 'pact':
			return `Pact ${d.pact} between ${n(d.a)} and ${n(d.b)}: ${esc(d.status)}`;
		case 'pact_broken':
			return `<b class="text-bad">${n(d.by)} broke pact ${d.pact} with ${n(d.against)}</b>`;
		case 'pact_withdraw':
			return `${n(d.by)} gave notice on pact ${d.pact}`;
		case 'pact_bounce':
			return `${n(d.player)}'s ship turned back (binding pact)`;
	}
	return esc(e.type);
}

/** Icon (static/art) for an event type, or null. Missing files simply don't show. */
export function eventIcon(e: { type: string; data: Record<string, unknown> }): string | null {
	switch (e.type) {
		case 'hire':
			return `specialists/${e.data.kind}`;
		case 'capture':
			return 'events/capture';
		case 'combat':
			return 'events/battle';
		case 'ship_combat':
			return 'events/sea_battle';
		case 'build_rig':
			return 'ports/rig';
		case 'rig_lost':
			return 'events/rig_lost';
		case 'escape':
			return 'events/escape';
		case 'gift':
		case 'gift_taken':
			return 'ships/gift';
		case 'back':
			return 'events/backing';
		case 'eliminated':
			return 'events/eliminated';
		case 'game_over':
			return 'events/win';
		case 'pact':
			return 'ui/pact';
		case 'pact_broken':
			return 'ui/pact_broken';
		case 'pact_withdraw':
			return 'events/withdraw';
	}
	return null;
}

/** The seat an event belongs to, for its icon colour. */
export function eventSeat(e: { type: string; data: Record<string, unknown> }): number {
	const d = e.data as Record<string, number>;
	return Number(d.player ?? d.to ?? d.attacker ?? d.by ?? d.a ?? d.winner ?? d.from ?? -1);
}
