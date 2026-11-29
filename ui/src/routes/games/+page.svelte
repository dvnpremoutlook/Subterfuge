<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import SeatChip from '$lib/components/SeatChip.svelte';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { ago, duration } from '$lib/format';

	let { data } = $props();

	function setParam(k: string, v: string | number | null) {
		const u = new URL(page.url);
		if (v === null || v === '') u.searchParams.delete(k);
		else u.searchParams.set(k, String(v));
		if (k !== 'page') u.searchParams.delete('page');
		goto(u, { keepFocus: true, noScroll: k !== 'page' });
	}
</script>

<div class="mb-4 flex flex-wrap items-end gap-3">
	<h1 class="mr-auto text-xl font-semibold">Games</h1>
	<label class="w-48">
		<span class="label">Agent</span>
		<select class="input" value={data.filter.agent ?? ''} onchange={(e) => setParam('agent', e.currentTarget.value)}>
			<option value="">All agents</option>
			{#each data.agents as a}<option value={a}>{a}</option>{/each}
		</select>
	</label>
	<label class="w-36">
		<span class="label">Status</span>
		<select class="input" value={data.filter.status ?? ''} onchange={(e) => setParam('status', e.currentTarget.value)}>
			<option value="">Any</option>
			<option value="running">Running</option>
			<option value="done">Done</option>
			<option value="failed">Failed</option>
		</select>
	</label>
	{#if data.filter.job}
		<button class="btn" onclick={() => setParam('job', null)}>Run #{data.filter.job} ✕</button>
	{/if}
</div>

<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line">
			<tr>
				<th class="th">Game</th><th class="th">Status</th><th class="th">Seats</th><th class="th">Result</th>
				<th class="th text-right">Msgs</th><th class="th text-right">Betrayals</th><th class="th">Run</th><th class="th">When</th>
			</tr>
		</thead>
		<tbody>
			{#each data.games as g}
				<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
					<td class="td"><a href="/games/{g.id}" class="text-accent hover:underline">#{g.id}</a></td>
					<td class="td"><StatusBadge status={g.status} /></td>
					<td class="td"><div class="flex min-w-64 flex-wrap gap-1">{#each g.seats as s}<SeatChip seat={s.seat} name={s.agent} winner={s.seat === g.winner} />{/each}</div></td>
					<td class="td whitespace-nowrap text-muted">
						{#if g.status === 'running'}hour {Math.round(g.hour)}/{g.max_hours}{:else if g.status === 'done'}{g.reason} · {Math.round(g.hour)} h{:else}–{/if}
					</td>
					<td class="td text-right text-muted">{g.messages}</td>
					<td class="td text-right text-muted">{g.breaches}</td>
					<td class="td text-xs whitespace-nowrap text-muted">{#if g.job_id}<a class="hover:text-ink" href="/games?job={g.job_id}">{g.job_label || `#${g.job_id}`}</a>{/if}</td>
					<td class="td text-xs whitespace-nowrap text-faint">{ago(g.started_at)} · {duration(g.started_at, g.finished_at)}</td>
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan="8">No games match.</td></tr>
			{/each}
		</tbody>
	</table>
</div>

<div class="mt-4 flex justify-between">
	<button class="btn" disabled={data.page <= 1} onclick={() => setParam('page', data.page - 1)}>← Newer</button>
	<span class="text-sm text-muted">Page {data.page}</span>
	<button class="btn" disabled={!data.more} onclick={() => setParam('page', data.page + 1)}>Older →</button>
</div>
