import postgres from 'postgres';
import { env } from '$env/dynamic/private';

// Read-mostly access to the simulation database. The UI only writes jobs.
export const sql = postgres(env.TIDE_DB || 'postgres://tide@127.0.0.1:5432/tidebound', {
	max: 8,
	idle_timeout: 30,
	transform: { undefined: null }
});
