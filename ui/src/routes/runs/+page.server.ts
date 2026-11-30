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
	// Workers seen in the last 30 s, and whether their LLM answers.
	const workers = await sql`
		SELECT w.name, w.job_id::int, w.cores, w.llm_url, w.llm_model, w.llm_ok, w.llm_error,
			extract(epoch FROM now() - w.llm_checked_at)::float8 AS checked_ago,
			(j.params ? 'train') AS training
		FROM workers w LEFT JOIN jobs j ON j.id = w.job_id
		WHERE w.seen_at > now() - interval '30 seconds' ORDER BY w.name`.catch(() => []); // before migration 007
	return { jobs, workers };
};

// A fresh seed range per run, so runs do not replay the same maps.
const newSeed = () => Math.floor(Date.now() / 1000) % 1_000_000_000;

export const actions: Actions = {
	// Fast self-play: trains both networks, nothing recorded but the networks.
	train: async ({ request }) => {
		const games = Number((await request.formData()).get('games'));
		if (!Number.isInteger(games) || games < 16 || games > 10_000_000)
			return fail(400, { train: true, error: 'Training games must be a whole number from 16 to 10,000,000.', games });
		const params = { seats: AGENTS, games, seed: newSeed(), train: {} };
		await sql`INSERT INTO jobs (label, params) VALUES ('training', ${sql.json(params)})`;
		return { train: true, created: games };
	},
	// Recorded games between the ten agents, to watch (and learn from).
	play: async ({ request }) => {
		const f = await request.formData();
		const games = Number(f.get('games'));
		const voice = f.get('voice') === 'on';
		if (voice) {
			const [ok] = await sql`SELECT 1 FROM workers WHERE llm_ok AND seen_at > now() - interval '30 seconds'`.catch(() => []);
			if (!ok) return fail(400, { play: true, error: 'No worker can reach an LLM right now, so the voice is off. Untick it, or start the model server (see above).', games });
		}
		if (!Number.isInteger(games) || games < 1 || games > 10000)
			return fail(400, { play: true, error: 'Games must be a whole number from 1 to 10000.', games });
		const params = { seats: AGENTS, games, seed: newSeed(), reflect: voice, voice, frame_every_h: 6 };
		await sql`INSERT INTO jobs (label, params) VALUES (${voice ? 'with LLM voice' : ''}, ${sql.json(params)})`;
		return { play: true, created: games };
	},
	cancel: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`UPDATE jobs SET status = 'cancelled', finished_at = coalesce(finished_at, now())
			WHERE id = ${id} AND status IN ('queued', 'running', 'paused')`;
		return { cancelled: id };
	},
	// the worker stops a paused run after the game in progress (training saves
	// every agent's networks every update); resume queues it to continue
	pause: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`UPDATE jobs SET status = 'paused' WHERE id = ${id} AND status IN ('queued', 'running')`;
		return { paused: id };
	},
	resume: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`UPDATE jobs SET status = 'queued', error = NULL WHERE id = ${id} AND status = 'paused'`;
		return { resumed: id };
	}
};
