import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const [counts] = await sql`
		SELECT
			(SELECT count(*) FROM games WHERE status = 'done')::int AS done,
			(SELECT count(*) FROM games WHERE status = 'running')::int AS running,
			(SELECT count(*) FROM jobs WHERE status = 'queued')::int AS queued,
			(SELECT count(*) FROM jobs WHERE status = 'running')::int AS jobs_running,
			(SELECT count(DISTINCT agent) FROM seats)::int AS agents,
			(SELECT count(*) FROM turns WHERE prompt IS NOT NULL)::int AS llm_turns,
			(SELECT coalesce(sum(prompt_tokens + completion_tokens), 0) FROM turns)::float8 AS llm_tokens`;
	const live = await sql`
		SELECT g.id::int, g.hour, g.max_hours, g.started_at, j.label AS job_label,
			(SELECT json_agg(json_build_object('seat', s.seat, 'agent', s.agent) ORDER BY s.seat) FROM seats s WHERE s.game_id = g.id) AS seats
		FROM games g LEFT JOIN jobs j ON j.id = g.job_id
		WHERE g.status = 'running' ORDER BY g.id DESC LIMIT 12`;
	const recent = await sql`
		SELECT g.id::int, g.hour, g.winner, g.reason, g.finished_at, j.label AS job_label,
			(SELECT json_agg(json_build_object('seat', s.seat, 'agent', s.agent) ORDER BY s.seat) FROM seats s WHERE s.game_id = g.id) AS seats,
			(SELECT count(*) FROM breaches b WHERE b.game_id = g.id)::int AS breaches
		FROM games g LEFT JOIN jobs j ON j.id = g.job_id
		WHERE g.status = 'done' ORDER BY g.id DESC LIMIT 10`;
	const top = await sql`
		SELECT agent, games::int, win_rate, betray_rate FROM agent_profiles
		WHERE games >= 5 ORDER BY win_rate DESC, games DESC LIMIT 8`;
	return { counts, live, recent, top };
};
