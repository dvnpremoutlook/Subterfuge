import { error } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

const WINDOW = 20;

export const load: PageServerLoad = async ({ params }) => {
	const agent = params.agent;
	const [profile] = await sql`SELECT * FROM agent_profiles WHERE agent = ${agent}`;
	if (!profile) error(404, `No finished games for ${agent}`);
	const series = await sql`
		SELECT g.id::int AS game, (g.winner IS NOT NULL AND g.winner = s.seat) AS won,
			(SELECT count(*) FROM seats x WHERE x.game_id = g.id)::int AS n
		FROM seats s JOIN games g ON g.id = s.game_id
		WHERE s.agent = ${agent} AND g.status = 'done' ORDER BY g.id, s.seat`;
	// rolling win rate over the last WINDOW games, downsampled to <= 200 points
	const points: { game: number; rate: number; n: number }[] = [];
	let wins = 0;
	const step = Math.max(1, Math.ceil(series.length / 200));
	series.forEach((r, i) => {
		wins += r.won ? 1 : 0;
		if (i >= WINDOW) wins -= series[i - WINDOW].won ? 1 : 0;
		const n = Math.min(i + 1, WINDOW);
		if (i >= Math.min(WINDOW, series.length) - 1 && ((i + 1) % step === 0 || i === series.length - 1)) points.push({ game: r.game, rate: wins / n, n });
	});
	const chance = series.length ? series.reduce((a, r) => a + 1 / r.n, 0) / series.length : 0;
	const recent = await sql`
		SELECT g.id::int, g.winner, g.reason, g.hour, s.seat, s.ore, s.alive,
			(SELECT count(*) FROM seats x WHERE x.game_id = g.id AND x.ore > s.ore)::int + 1 AS place,
			(SELECT count(*) FROM seats x WHERE x.game_id = g.id)::int AS n,
			(SELECT count(*) FROM breaches b WHERE b.game_id = g.id AND b.by_seat = s.seat)::int AS broke,
			(SELECT count(*) FROM breaches b WHERE b.game_id = g.id AND b.against = s.seat)::int AS betrayed
		FROM seats s JOIN games g ON g.id = s.game_id
		WHERE s.agent = ${agent} AND g.status = 'done' ORDER BY g.id DESC LIMIT 20`;
	const relations = await sql`
		WITH p AS (
			SELECT pacts.status, pacts.broken_by, sa.agent AS aa, sb.agent AS ab, pacts.a, pacts.b
			FROM pacts JOIN games g ON g.id = pacts.game_id AND g.status = 'done'
			JOIN seats sa ON sa.game_id = pacts.game_id AND sa.seat = pacts.a
			JOIN seats sb ON sb.game_id = pacts.game_id AND sb.seat = pacts.b
			WHERE pacts.status IN ('active', 'ended', 'broken') AND (sa.agent = ${agent} OR sb.agent = ${agent})
		)
		SELECT CASE WHEN aa = ${agent} THEN ab ELSE aa END AS other, count(*)::int AS signed,
			count(*) FILTER (WHERE status = 'broken' AND broken_by = CASE WHEN aa = ${agent} THEN a ELSE b END)::int AS i_broke,
			count(*) FILTER (WHERE status = 'broken' AND broken_by <> CASE WHEN aa = ${agent} THEN a ELSE b END)::int AS they_broke
		FROM p GROUP BY 1 ORDER BY signed DESC`;
	const lessons = await sql`SELECT r.game_id::int, r.text FROM reflections r JOIN games g ON g.id = r.game_id
		WHERE r.agent = ${agent} ORDER BY r.game_id DESC LIMIT 15`;
	// Self-written identities, newest first (agent-N seats rewrite theirs after each game).
	const identities = await sql`SELECT game_id::int, text FROM identities WHERE agent = ${agent} ORDER BY game_id DESC LIMIT 10`;
	const [usage] = await sql`SELECT count(*)::int AS turns, count(DISTINCT t.game_id)::int AS games,
			coalesce(sum(t.prompt_tokens), 0)::float8 AS prompt, coalesce(sum(t.completion_tokens), 0)::float8 AS output,
			coalesce(avg(t.latency_ms), 0)::float8 AS latency
		FROM turns t JOIN seats s ON s.game_id = t.game_id AND s.seat = t.seat
		WHERE s.agent = ${agent} AND t.requests > 0`;
	return { agent, profile, points, chance, window: WINDOW, recent, relations, lessons, usage, identities };
};
