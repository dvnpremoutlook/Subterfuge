import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const adapters = await sql`SELECT version, created_at, groups_used, steps, metrics FROM adapters ORDER BY version DESC`;
	// What each version's decisions looked like while collecting.
	const collected = await sql`
		SELECT version, count(*)::int AS groups,
			count(*) FILTER (WHERE reward_std > 0.02)::int AS usable,
			avg(reward_mean)::float8 AS mean_reward,
			avg((candidates->chosen->>'reward')::float8 - reward_mean)::float8 AS best_gain,
			count(*) FILTER (WHERE trained_in IS NOT NULL)::int AS trained,
			(SELECT count(*) FROM rl_groups x, jsonb_array_elements(x.candidates) c
				WHERE x.version = g.version AND c->>'error' IS NOT NULL)::float8
				/ nullif(sum(jsonb_array_length(candidates)), 0) AS invalid
		FROM rl_groups g GROUP BY version ORDER BY version`;
	// How each versioned seat actually played (learners and @base controls).
	const seats = await sql`
		SELECT s.agent, count(*)::int AS games,
			(count(*) FILTER (WHERE g.winner = s.seat))::float8 / count(*) AS win_rate,
			avg(s.ore)::float8 AS ore,
			avg((SELECT count(*) FROM seats x WHERE x.game_id = g.id AND x.ore > s.ore) + 1)::float8 AS place,
			avg((SELECT count(*) FROM seats x WHERE x.game_id = g.id))::float8 AS players
		FROM seats s JOIN games g ON g.id = s.game_id AND g.status = 'done'
		WHERE s.agent LIKE 'llm-%@%' GROUP BY s.agent ORDER BY s.agent`;
	const recent = await sql`
		SELECT id::int, game_id::int, agent, t, reward_mean, reward_std, chosen,
			(candidates->chosen->>'reward')::float8 AS chosen_reward, jsonb_array_length(candidates) AS n
		FROM rl_groups ORDER BY id DESC LIMIT 25`;
	return { adapters, collected, seats, recent };
};
