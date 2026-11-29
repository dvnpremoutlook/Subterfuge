import { error, json } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { RequestHandler } from './$types';

// Incremental game feed: frames after hour fh, events after seq ev, messages
// after id msg, and all pacts. Launch/arrive events are left out (the frames
// already show ships).
export const GET: RequestHandler = async ({ params, url }) => {
	const id = Number(params.id);
	if (!Number.isInteger(id)) error(404);
	const fh = Number(url.searchParams.get('fh') ?? -1);
	const ev = Number(url.searchParams.get('ev') ?? -1);
	const msg = Number(url.searchParams.get('msg') ?? 0);
	const [game] = await sql`SELECT status, hour, winner, reason, error FROM games WHERE id = ${id}`;
	if (!game) error(404);
	const [frames, events, messages, pacts] = await Promise.all([
		sql`SELECT data FROM frames WHERE game_id = ${id} AND hour > ${fh} ORDER BY hour`,
		sql`SELECT seq, t, type, data FROM events WHERE game_id = ${id} AND seq > ${ev}
			AND type NOT IN ('launch', 'arrive') ORDER BY seq LIMIT 20000`,
		sql`SELECT id, t, sender, recipient, kind, pact, text FROM messages WHERE game_id = ${id} AND id > ${msg} ORDER BY id`,
		sql`SELECT id, a, b, hours, proposed_at, started_at, ends_at, status, broken_by, withdrawn_by FROM pacts WHERE game_id = ${id} ORDER BY id`
	]);
	return json({ game, frames: frames.map((f) => f.data), events, messages, pacts });
};
