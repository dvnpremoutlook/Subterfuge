import { error, json } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { RequestHandler } from './$types';

// Incremental game feed: frames after hour fh (none with nf=1, when the page
// replays the order log instead), order-log chunks after oc, events after
// seq ev, messages after id msg, and all pacts. Launch/arrive events are left
// out (frames and the replay already show ships).
export const GET: RequestHandler = async ({ params, url }) => {
	const id = Number(params.id);
	if (!Number.isInteger(id)) error(404);
	const fh = Number(url.searchParams.get('fh') ?? -1);
	const ev = Number(url.searchParams.get('ev') ?? -1);
	const msg = Number(url.searchParams.get('msg') ?? 0);
	const tx = Number(url.searchParams.get('tx') ?? -1);
	const oc = Number(url.searchParams.get('oc') ?? -1);
	const noFrames = url.searchParams.get('nf') === '1';
	const [game] = await sql`SELECT status, hour, winner, reason, error FROM games WHERE id = ${id}`;
	if (!game) error(404);
	const [frames, orders, events, messages, pacts, turns] = await Promise.all([
		noFrames ? [] : sql`SELECT data FROM frames WHERE game_id = ${id} AND hour > ${fh} ORDER BY hour`,
		sql`SELECT chunk, data FROM orders WHERE game_id = ${id} AND chunk > ${oc} ORDER BY chunk`,
		sql`SELECT seq, t, type, data FROM events WHERE game_id = ${id} AND seq > ${ev}
			AND type NOT IN ('launch', 'arrive') ORDER BY seq LIMIT 20000`,
		sql`SELECT id, t, sender, recipient, kind, pact, text FROM messages WHERE game_id = ${id} AND id > ${msg} ORDER BY id`,
		sql`SELECT id, a, b, hours, proposed_at, started_at, ends_at, status, broken_by, withdrawn_by FROM pacts WHERE game_id = ${id} ORDER BY id`,
		sql`SELECT idx, seat, t, brain, error IS NOT NULL AS error, fallback, prompt IS NOT NULL AS llm,
			decision->>'stance' AS stance, coalesce(jsonb_array_length(decision->'betray'), 0) AS betray,
			decision->'relations' AS relations,
			prompt_tokens, completion_tokens, cached_tokens, latency_ms
			FROM turns WHERE game_id = ${id} AND idx > ${tx} ORDER BY idx`
	]);
	return json({ game, frames: frames.map((f) => f.data), orders, events, messages, pacts, turns });
};
