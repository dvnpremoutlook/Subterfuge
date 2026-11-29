import { sql } from '$lib/server/db';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ url }) => {
	const list = await sql`SELECT name, evals, updated_at, jsonb_array_length(coalesce(data->'elites', '[]')) AS cells
		FROM archives ORDER BY updated_at DESC`;
	const name = url.searchParams.get('name') ?? list[0]?.name ?? null;
	const [archive] = name ? await sql`SELECT name, evals, updated_at, data FROM archives WHERE name = ${name}` : [];
	return { list, archive: archive ?? null };
};
