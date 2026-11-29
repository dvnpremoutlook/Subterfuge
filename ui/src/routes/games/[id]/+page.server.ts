import { error } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { Seat } from '$lib/types';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params }) => {
	const id = Number(params.id);
	if (!Number.isInteger(id)) error(404, 'No such game');
	const [game] = await sql`
		SELECT g.id::int, g.job_id::int, j.label AS job_label, g.seed::text, g.status, g.started_at, g.finished_at,
			g.hour, g.max_hours, g.winner, g.reason, g.error, g.map, g.frame_every_h, g.config->'binding_pacts' AS binding, (g.config->>'victory_ore')::float8 AS victory,
			g.config, (SELECT count(*) FROM orders o WHERE o.game_id = g.id)::int AS order_chunks
		FROM games g LEFT JOIN jobs j ON j.id = g.job_id WHERE g.id = ${id}`;
	if (!game) error(404, 'No such game');
	const seats = await sql<Seat[]>`SELECT seat, agent, kind, ore, ports, alive FROM seats WHERE game_id = ${id} ORDER BY seat`;
	return { game, seats };
};
