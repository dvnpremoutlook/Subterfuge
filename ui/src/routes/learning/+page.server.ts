import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

// One training run at a time (newest by default), so data from earlier
// setups never mixes in. A run's updates are the nets rows it saved.
export const load: PageServerLoad = async ({ url }) => {
	const runs = await sql`
		SELECT j.id::int, j.status, j.games_done, (j.params->>'games')::int AS games, j.created_at, j.started_at,
			j.finished_at, coalesce((j.params->'train'->>'batch')::int, 16) AS batch,
			coalesce((j.params->'train'->>'eval_every')::int, 25) AS eval_every,
			(SELECT count(*) FROM nets n WHERE n.job_id = j.id)::int AS updates
		FROM jobs j WHERE j.params ? 'train' ORDER BY j.id DESC LIMIT 50`.catch(() => []);
	const want = Number(url.searchParams.get('run'));
	const run = runs.find((r) => r.id === want) ?? runs.find((r) => r.updates > 0 || r.status === 'running') ?? runs[0] ?? null;
	const updates = run
		? await sql`
			WITH x AS (
				SELECT model, version, games, created_at, metrics,
					row_number() OVER (PARTITION BY model ORDER BY version) AS i,
					count(*) OVER (PARTITION BY model) AS n
				FROM nets WHERE job_id = ${run.id})
			SELECT model, version, games, created_at, metrics FROM x
			WHERE metrics ? 'eval' OR i % greatest(1, n / 400) = 0 OR i = 1 OR i = n
			ORDER BY model, version`
		: [];
	// the networks agents play with right now (newest of each model, any run)
	const current = await sql`
		SELECT DISTINCT ON (model) model, version, games, created_at, job_id::int FROM nets
		WHERE data IS NOT NULL ORDER BY model, version DESC`.catch(() => []);
	return { runs, run, updates, current };
};
