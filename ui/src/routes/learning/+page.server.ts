import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	// Every update of both models, thinned to about 500 per model, keeping
	// every update that has an evaluation.
	const updates = await sql`
		WITH x AS (
			SELECT model, version, games, created_at, metrics,
				row_number() OVER (PARTITION BY model ORDER BY version) AS i,
				count(*) OVER (PARTITION BY model) AS n
			FROM nets WHERE model IN ('tactics', 'diplomacy'))
		SELECT model, version, games, created_at, metrics FROM x
		WHERE metrics ? 'eval' OR i % greatest(1, n / 500) = 0 OR i = n
		ORDER BY model, version`;
	const training = await sql`
		SELECT id::int, status, games_done, (params->>'games')::int AS games, started_at, finished_at
		FROM jobs WHERE params ? 'train' ORDER BY id DESC LIMIT 1`;
	// Wins per agent over the last 50 recorded agent games.
	const wins = await sql`
		WITH recent AS (
			SELECT g.id, g.winner FROM games g
			WHERE g.status = 'done' AND EXISTS (SELECT 1 FROM seats s WHERE s.game_id = g.id AND s.agent LIKE 'agent-%')
			ORDER BY g.id DESC LIMIT 50)
		SELECT s.agent, count(*)::int AS games, count(*) FILTER (WHERE r.winner = s.seat)::int AS wins,
			avg(s.ore)::float8 AS ore, avg(s.ports)::float8 AS ports
		FROM recent r JOIN seats s ON s.game_id = r.id WHERE s.agent LIKE 'agent-%'
		GROUP BY s.agent ORDER BY wins DESC, ore DESC`;
	return { updates, training: training[0] ?? null, wins };
};
