import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

// Token usage of LLM diplomacy turns, as reported by the model server.
export const load: PageServerLoad = async () => {
	const [totals] = await sql`
		SELECT count(*)::int AS turns, coalesce(sum(requests), 0)::int AS requests,
			coalesce(sum(prompt_tokens), 0)::float8 AS prompt, coalesce(sum(cached_tokens), 0)::float8 AS cached,
			coalesce(sum(completion_tokens), 0)::float8 AS output, coalesce(avg(latency_ms), 0)::float8 AS latency,
			count(*) FILTER (WHERE error IS NOT NULL)::int AS errors,
			count(DISTINCT game_id)::int AS games
		FROM turns WHERE requests > 0`;
	const byAgent = await sql`
		SELECT s.agent, count(*)::int AS turns, count(DISTINCT t.game_id)::int AS games,
			avg(t.prompt_tokens)::float8 AS prompt, avg(t.completion_tokens)::float8 AS output,
			(sum(t.cached_tokens)::float8 / nullif(sum(t.prompt_tokens), 0)) AS cache,
			avg(t.latency_ms)::float8 AS latency, avg(t.requests)::float8 AS requests,
			sum(t.prompt_tokens + t.completion_tokens)::float8 AS total,
			count(*) FILTER (WHERE t.error IS NOT NULL)::int AS errors
		FROM turns t JOIN seats s ON s.game_id = t.game_id AND s.seat = t.seat
		WHERE t.requests > 0 GROUP BY s.agent ORDER BY total DESC`;
	const byGame = await sql`
		SELECT t.game_id::int AS id, g.status, g.hour, g.started_at, g.finished_at, count(*)::int AS turns,
			count(DISTINCT t.seat)::int AS llm_seats,
			sum(t.prompt_tokens)::float8 AS prompt, sum(t.cached_tokens)::float8 AS cached,
			sum(t.completion_tokens)::float8 AS output, sum(t.latency_ms)::float8 AS model_ms
		FROM turns t JOIN games g ON g.id = t.game_id
		WHERE t.requests > 0 GROUP BY t.game_id, g.status, g.hour, g.started_at, g.finished_at
		ORDER BY t.game_id DESC LIMIT 30`;
	return { totals, byAgent, byGame };
};
