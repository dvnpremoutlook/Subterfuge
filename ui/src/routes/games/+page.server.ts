import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

const PAGE = 50;

export const load: PageServerLoad = async ({ url }) => {
	const agent = url.searchParams.get('agent') || null;
	const status = url.searchParams.get('status') || null;
	const job = Number(url.searchParams.get('job')) || null;
	const page = Math.max(1, Number(url.searchParams.get('page')) || 1);
	const where = sql`WHERE true
		${status ? sql`AND g.status = ${status}` : sql``}
		${job ? sql`AND g.job_id = ${job}` : sql``}
		${agent ? sql`AND EXISTS (SELECT 1 FROM seats s WHERE s.game_id = g.id AND s.agent = ${agent})` : sql``}`;
	const games = await sql`
		SELECT g.id::int, g.status, g.hour, g.max_hours, g.winner, g.reason, g.started_at, g.finished_at,
			g.job_id::int, j.label AS job_label,
			(SELECT json_agg(json_build_object('seat', s.seat, 'agent', s.agent, 'ore', s.ore) ORDER BY s.seat) FROM seats s WHERE s.game_id = g.id) AS seats,
			(SELECT count(*) FROM breaches b WHERE b.game_id = g.id)::int AS breaches,
			(SELECT count(*) FROM messages m WHERE m.game_id = g.id)::int AS messages
		FROM games g LEFT JOIN jobs j ON j.id = g.job_id
		${where}
		ORDER BY g.id DESC LIMIT ${PAGE + 1} OFFSET ${(page - 1) * PAGE}`;
	const agents = await sql`SELECT DISTINCT agent FROM seats ORDER BY agent`;
	return {
		games: games.slice(0, PAGE),
		more: games.length > PAGE,
		page,
		filter: { agent, status, job },
		agents: agents.map((a) => a.agent as string)
	};
};
