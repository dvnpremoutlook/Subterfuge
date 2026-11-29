import { fail } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import { AGENTS } from '$lib/seats';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const jobs = await sql`
		SELECT j.id::int, j.label, j.status, j.params, j.worker, j.created_at, j.started_at, j.finished_at,
			j.games_done, j.error,
			(SELECT count(*) FROM games g WHERE g.job_id = j.id AND g.status = 'running')::int AS running,
			(SELECT coalesce(sum(t.prompt_tokens + t.completion_tokens), 0) FROM turns t JOIN games g ON g.id = t.game_id
				WHERE g.job_id = j.id)::float8 AS tokens
		FROM jobs j ORDER BY j.id DESC LIMIT 100`;
	return { jobs };
};

export const actions: Actions = {
	create: async ({ request }) => {
		const games = Number((await request.formData()).get('games'));
		if (!Number.isInteger(games) || games < 1 || games > 10000)
			return fail(400, { error: 'Games must be a whole number from 1 to 10000.', games });
		// A fresh seed range per run, so runs do not replay the same maps.
		const seed = Math.floor(Date.now() / 1000) % 1_000_000_000;
		const params = { seats: AGENTS, games, seed, reflect: true, frame_every_h: 1 };
		await sql`INSERT INTO jobs (label, params) VALUES ('', ${sql.json(params)})`;
		return { created: games };
	},
	cancel: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`UPDATE jobs SET status = 'cancelled', finished_at = coalesce(finished_at, now())
			WHERE id = ${id} AND status IN ('queued', 'running')`;
		return { cancelled: id };
	}
};
