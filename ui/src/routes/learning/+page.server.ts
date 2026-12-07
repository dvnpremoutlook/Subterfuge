import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

// One training run at a time (newest by default), so data from earlier
// setups never mixes in.
export const load: PageServerLoad = async ({ url }) => {
	const runs = await sql`
		SELECT j.id::int, j.status, j.games_done, (j.params->>'games')::int AS games, j.created_at, j.started_at,
			j.finished_at, coalesce((j.params->'train'->>'batch')::int, 32) AS batch,
			coalesce((j.params->'train'->>'eval_every')::int, 25) AS eval_every,
			(j.params->'train'->>'eval_every_games')::int AS eval_every_games,
			(j.params->'train'->>'eval_every')::int AS eval_every_set,
			(SELECT count(*) FROM nets n WHERE n.job_id = j.id)::int AS updates
		FROM jobs j WHERE j.params ? 'train' ORDER BY j.id DESC LIMIT 50`.catch(() => []);
	const want = Number(url.searchParams.get('run'));
	const run = runs.find((r) => r.id === want) ?? runs.find((r) => r.updates > 0 || r.status === 'running') ?? runs[0] ?? null;
	// benchmarks: this run's, and ones run by hand (tideworker -bench), newest first
	const benches = await sql`
		SELECT id::int, job_id::int, created_at, a, b, games, data FROM benchmarks
		WHERE job_id = ${run?.id ?? 0} OR job_id IS NULL ORDER BY id DESC LIMIT 12`.catch(() => []);
	if (!run) return { runs, run, checks: [], drift: [], agents: [], benches };

	// checks: the evals table, or (runs before it) the eval kept in the shared tactics model's metrics
	const checks = await sql`
		SELECT games, data FROM evals WHERE job_id = ${run.id}
		UNION ALL
		SELECT games, metrics->'eval' FROM nets WHERE job_id = ${run.id} AND model = 'tactics' AND metrics ? 'eval'
		ORDER BY games`.catch(() => []);

	// (networks saved without an update, e.g. restored by the regression guard,
	// carry no heuristic shares and are skipped)
	// how far each decision moved from its hint: share of choices matching it
	// in the run's first and last few updates, averaged over the agents
	const drift = await sql`
		WITH r AS (
			SELECT split_part(model, '/', 1) AS base, metrics->'heuristic' AS h,
				row_number() OVER (PARTITION BY model ORDER BY version) AS i,
				row_number() OVER (PARTITION BY model ORDER BY version DESC) AS j
			FROM nets WHERE job_id = ${run.id} AND jsonb_typeof(metrics->'heuristic') = 'object')
		SELECT base, k AS head,
			avg((h->>k)::float8) FILTER (WHERE i <= 3) AS start,
			avg((h->>k)::float8) FILTER (WHERE j <= 3) AS now
		FROM r, jsonb_object_keys(h) k WHERE i <= 3 OR j <= 3 GROUP BY base, k`;

	// each agent's own networks in this run
	const agents = await sql`
		SELECT split_part(model, '/', 2) AS agent, split_part(model, '/', 1) AS base, max(version)::int AS version,
			max(games)::int AS games,
			(array_agg(metrics->'heuristic' ORDER BY version DESC)
				FILTER (WHERE jsonb_typeof(metrics->'heuristic') = 'object'))[1] AS heuristic
		FROM nets WHERE job_id = ${run.id} AND model LIKE '%/agent-%' GROUP BY 1, 2`;
	return { runs, run, checks, drift, agents, benches };
};
