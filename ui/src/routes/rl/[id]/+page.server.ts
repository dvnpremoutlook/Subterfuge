import { error } from '@sveltejs/kit';
import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params }) => {
	const id = Number(params.id);
	if (!Number.isInteger(id)) error(404);
	const [group] = await sql`SELECT id::int, game_id::int, seat, t, agent, version, prompt, candidates, chosen,
		reward_mean, reward_std, trained_in FROM rl_groups WHERE id = ${id}`;
	if (!group) error(404, 'No such group');
	return { group };
};
