import { fail } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import { SEAT_NAMES, isSeatName } from '$lib/seats';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const jobs = await sql`
		SELECT j.id::int, j.label, j.status, j.params, j.worker, j.created_at, j.started_at, j.finished_at,
			j.games_done, j.error,
			(SELECT count(*) FROM games g WHERE g.job_id = j.id AND g.status = 'running')::int AS running,
			(SELECT coalesce(sum(t.prompt_tokens + t.completion_tokens), 0) FROM turns t JOIN games g ON g.id = t.game_id
				WHERE g.job_id = j.id)::float8 AS tokens
		FROM jobs j ORDER BY j.id DESC LIMIT 100`;
	const archives = await sql`SELECT name FROM archives ORDER BY updated_at DESC`;
	return { jobs, archives: archives.map((a) => a.name as string), seatNames: SEAT_NAMES };
};

const CONFIG_KEY = /^[a-z_]+$/;

export const actions: Actions = {
	create: async ({ request }) => {
		const f = await request.formData();
		const values = Object.fromEntries([...f.entries()].map(([k, v]) => [k, String(v)]));
		const seats = values.seats.split(/[\s,]+/).filter(Boolean);
		const games = Number(values.games);
		const seed = Number(values.seed || 1);
		const frameEvery = Number(values.frame_every_h || 1);
		const variety = Number(values.variety || 0.3);
		const errors: string[] = [];
		if (seats.length < 2 || seats.length > 10) errors.push('Pick 2 to 10 seats.');
		const unknown = seats.filter((s) => !isSeatName(s));
		if (unknown.length) errors.push(`Unknown seats: ${unknown.join(', ')}.`);
		if (!Number.isInteger(games) || games < 1 || games > 100000) errors.push('Games must be 1 to 100000.');
		if (!Number.isSafeInteger(seed)) errors.push('Seed must be an integer.');
		if (!(frameEvery >= 0.5 && frameEvery <= 48)) errors.push('Frame interval must be 0.5 to 48 hours.');
		if (!(variety >= 0 && variety <= 1)) errors.push('Variety must be between 0 and 1.');
		const set: Record<string, string> = {};
		for (const line of (values.set ?? '').split('\n')) {
			const l = line.trim();
			if (!l) continue;
			const [k, ...rest] = l.split('=');
			if (!CONFIG_KEY.test(k.trim()) || !rest.length) errors.push(`Bad config line "${l}" (use key=value).`);
			else set[k.trim()] = rest.join('=').trim();
		}
		if (values.binding === 'on') set.binding_pacts = 'true';
		const rl = values.rl === 'on';
		const group = Number(values.rl_group || 4),
			rollouts = Number(values.rl_rollouts || 4);
		if (rl && !(group >= 2 && group <= 16 && rollouts >= 1 && rollouts <= 32)) errors.push('RL: group 2-16, playouts 1-32.');
		if (rl && !seats.some((s) => s.startsWith('llm-') && !s.endsWith('@base')))
			errors.push('RL needs at least one llm-* learner seat (not @base).');
		const rlVersion = (values.rl_version ?? '').trim();
		if (rlVersion && !/^v\d+$/.test(rlVersion)) errors.push('RL version looks like v3.');
		if (errors.length) return fail(400, { errors, values });
		const params = {
			seats,
			games,
			seed,
			set,
			archive: values.archive || undefined,
			frame_every_h: frameEvery,
			variety,
			reflect: values.reflect === 'on',
			rl: rl ? { group, rollouts } : undefined,
			rl_version: rl && rlVersion ? rlVersion : undefined,
			lora: values.lora === 'on' || undefined
		};
		await sql`INSERT INTO jobs (label, params) VALUES (${values.label?.trim() ?? ''}, ${sql.json(params)})`;
		return { created: true };
	},
	cancel: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`UPDATE jobs SET status = 'cancelled', finished_at = coalesce(finished_at, now())
			WHERE id = ${id} AND status IN ('queued', 'running')`;
		return { cancelled: id };
	},
	retry: async ({ request }) => {
		const id = Number((await request.formData()).get('id'));
		await sql`INSERT INTO jobs (label, params) SELECT label, params FROM jobs WHERE id = ${id}`;
		return { created: true };
	}
};
