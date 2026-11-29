import { error } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params }) => {
	const id = Number(params.id),
		idx = Number(params.idx);
	if (!Number.isInteger(id) || !Number.isInteger(idx)) error(404);
	const [turn] = await sql`SELECT idx, seat, t, brain, prompt, response, decision, error, fallback,
		prompt_tokens, completion_tokens, cached_tokens, requests, latency_ms FROM turns
		WHERE game_id = ${id} AND idx = ${idx}`;
	if (!turn) error(404, 'No such turn');
	const seats = await sql`SELECT seat, agent FROM seats WHERE game_id = ${id} ORDER BY seat`;
	const [nav] = await sql`SELECT
		(SELECT max(idx) FROM turns WHERE game_id = ${id} AND seat = ${turn.seat} AND idx < ${idx}) AS prev,
		(SELECT min(idx) FROM turns WHERE game_id = ${id} AND seat = ${turn.seat} AND idx > ${idx}) AS next`;
	return { gameId: id, turn, names: seats.map((s) => s.agent as string), nav };
};
