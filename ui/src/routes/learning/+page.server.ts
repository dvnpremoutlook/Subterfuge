import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const updates = await sql`
		SELECT version, created_at, game_id::int, games, metrics
		FROM nets ORDER BY version DESC LIMIT 2000`;
	// Wins per agent over the last 50 finished agent games.
	const wins = await sql`
		WITH recent AS (
			SELECT g.id, g.winner FROM games g
			WHERE g.status = 'done' AND EXISTS (SELECT 1 FROM seats s WHERE s.game_id = g.id AND s.agent LIKE 'agent-%')
			ORDER BY g.id DESC LIMIT 50)
		SELECT s.agent, count(*)::int AS games, count(*) FILTER (WHERE r.winner = s.seat)::int AS wins,
			avg(s.ore)::float8 AS ore, avg(s.ports)::float8 AS ports
		FROM recent r JOIN seats s ON s.game_id = r.id WHERE s.agent LIKE 'agent-%'
		GROUP BY s.agent ORDER BY wins DESC, ore DESC`;
	return { updates: updates.reverse(), wins };
};
