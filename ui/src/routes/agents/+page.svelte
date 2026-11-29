<script lang="ts">
	import { kindOf } from '$lib/seats';
	import { pct } from '$lib/format';

	let { data } = $props();
	type Row = (typeof data.profiles)[number];
	const cols: { key: keyof Row | 'kind' | 'msgs'; label: string; fmt?: (r: Row) => string; title?: string }[] = [
		{ key: 'agent', label: 'Agent' },
		{ key: 'kind', label: 'Kind', fmt: (r) => kindOf(r.agent) },
		{ key: 'games', label: 'Games' },
		{ key: 'win_rate', label: 'Win', fmt: (r) => pct(r.win_rate, 1) },
		{ key: 'betray_rate', label: 'Betray rate', fmt: (r) => pct(r.betray_rate), title: 'Share of games in which it broke a pact (smoothed)' },
		{ key: 'pacts_kept', label: 'Kept' },
		{ key: 'pacts_broken', label: 'Broken' },
		{ key: 'times_betrayed', label: 'Betrayed' },
		{ key: 'mean_breach_h', label: 'Breaks at', fmt: (r) => (r.pacts_broken ? `${Math.round(r.mean_breach_h)} h` : '–'), title: 'Mean game hour of its betrayals' },
		{ key: 'pacts_refused', label: 'Refused' },
		{ key: 'msgs', label: 'Msgs/game', fmt: (r) => (r.messages_sent / Math.max(1, r.games)).toFixed(1) }
	];
	let sortKey = $state<string>('games');
	let desc = $state(true);
	const val = (r: Row, k: string): number | string =>
		k === 'kind' ? kindOf(r.agent) : k === 'msgs' ? r.messages_sent / Math.max(1, r.games) : (r[k as keyof Row] as number | string);
	const rows = $derived(
		[...data.profiles].sort((a, b) => {
			const x = val(a, sortKey),
				y = val(b, sortKey);
			const c = typeof x === 'string' ? x.localeCompare(String(y)) : x - (y as number);
			return desc ? -c : c;
		})
	);
	function sortBy(k: string) {
		if (sortKey === k) desc = !desc;
		else {
			sortKey = k;
			desc = k !== 'agent' && k !== 'kind';
		}
	}
</script>

<svelte:head><title>Agents · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Agents</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	Reputations from every finished game. These are the same numbers agents see about each other before a game; betray rate is
	the share of games in which an agent broke at least one pact.
</p>

<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line">
			<tr>
				{#each cols as c}
					<th class="th {c.key === 'agent' || c.key === 'kind' ? '' : 'text-right'}" title={c.title} aria-sort={sortKey === c.key ? (desc ? 'descending' : 'ascending') : 'none'}>
						<button class="uppercase hover:text-ink" onclick={() => sortBy(c.key as string)}>
							{c.label}{sortKey === c.key ? (desc ? ' ↓' : ' ↑') : ''}
						</button>
					</th>
				{/each}
			</tr>
		</thead>
		<tbody>
			{#each rows as r}
				<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
					{#each cols as c}
						<td class="td {c.key === 'agent' || c.key === 'kind' ? '' : 'text-right'} {c.key === 'agent' ? '' : 'text-muted'}">
							{#if c.key === 'agent'}
								<a href="/agents/{encodeURIComponent(r.agent)}" class="font-medium text-ink hover:text-accent">{r.agent}</a>
							{:else}
								{c.fmt ? c.fmt(r) : r[c.key as keyof Row]}
							{/if}
						</td>
					{/each}
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan={cols.length}>No finished games yet.</td></tr>
			{/each}
		</tbody>
	</table>
</div>
