import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const profiles = await sql`SELECT agent, games::int, wins::int, win_rate, betray_rate, reliability,
		pacts_proposed::int, pacts_accepted::int, pacts_refused::int, pacts_kept::int, pacts_broken::int, times_betrayed::int,
		games_with_breach::int, mean_breach_h, messages_sent::int
		FROM agent_profiles ORDER BY games DESC, agent`;
	return { profiles };
};
