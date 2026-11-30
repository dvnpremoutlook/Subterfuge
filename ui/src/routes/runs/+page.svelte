<script lang="ts">
	import { enhance } from '$app/forms';
	import { invalidateAll } from '$app/navigation';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { ago, compact, duration } from '$lib/format';

	let { data, form } = $props();

	$effect(() => {
		if (!data.jobs.some((j) => j.status === 'queued' || j.status === 'running')) return;
		const id = setInterval(() => invalidateAll(), 3000);
		return () => clearInterval(id);
	});
	const rate = (j: (typeof data.jobs)[number]) => {
		if (!j.started_at || !j.games_done) return '';
		const h = (new Date(j.finished_at ?? Date.now()).getTime() - new Date(j.started_at).getTime()) / 3.6e6;
		return h > 0 ? `${compact(j.games_done / h)} games/h` : '';
	};
</script>

<svelte:head><title>Runs · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Runs</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	The ten agents each have two trained networks: diplomacy (pacts, betrayals, who to fear and who to hit) and tactics
	(subs, hires, rigs). Training plays fast games with no LLM; playing records games you can watch, and the networks
	learn from those too.
</p>

<div class="mb-6 grid gap-4 md:grid-cols-2">
	<form method="POST" action="?/train" use:enhance class="card space-y-3 p-4">
		<h2 class="font-semibold">Train</h2>
		<p class="text-xs text-muted">Self-play against the current networks, past versions and the scripted personas, on every CPU core the worker has. Nothing is recorded but the networks; progress is on the Learning page.</p>
		<div class="flex flex-wrap items-end gap-3">
			<label class="min-w-32 flex-1"><span class="label">Training games</span>
				<input name="games" type="number" min="16" max="10000000" step="16" class="input" value={form?.train ? form.games : 20000} /></label>
			<button class="btn btn-primary">Train</button>
		</div>
		{#if form?.train && form?.error}<p class="text-sm text-bad">{form.error}</p>{/if}
		{#if form?.train && form?.created}<p class="text-sm text-good">Queued {compact(form.created)} training games.</p>{/if}
	</form>

	<form method="POST" action="?/play" use:enhance class="card space-y-3 p-4">
		<h2 class="font-semibold">Play</h2>
		<p class="text-xs text-muted">Recorded games between the ten agents, to watch on the Games page. With the LLM voice they also talk (the worker needs a model server); without it they act in silence and each game takes seconds.</p>
		<div class="flex flex-wrap items-end gap-3">
			<label class="min-w-24 flex-1"><span class="label">Games</span>
				<input name="games" type="number" min="1" max="10000" class="input" value={form?.play ? form.games : 5} /></label>
			<label class="flex items-center gap-2 pb-2 text-sm"><input type="checkbox" name="voice" class="accent-accent" /> LLM voice</label>
			<button class="btn btn-primary">Play</button>
		</div>
		{#if form?.play && form?.error}<p class="text-sm text-bad">{form.error}</p>{/if}
		{#if form?.play && form?.created}<p class="text-sm text-good">Queued {form.created} games.</p>{/if}
	</form>
</div>

<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line"><tr><th class="th">Run</th><th class="th">Kind</th><th class="th">Status</th><th class="th w-48">Progress</th><th class="th">When</th><th class="th"></th></tr></thead>
		<tbody>
			{#each data.jobs as j (j.id)}
				{@const training = !!j.params.train}
				<tr class="border-b border-line/60 align-top last:border-0 hover:bg-raised/50">
					<td class="td">
						{#if training}<a href="/learning" class="text-accent hover:underline">#{j.id}</a>
						{:else}<a href="/games?job={j.id}" class="text-accent hover:underline">#{j.id}</a>{/if}
					</td>
					<td class="td text-xs text-muted">{training ? 'training' : j.params.voice ? 'play · LLM voice' : 'play'}</td>
					<td class="td"><StatusBadge status={j.status} />
						{#if j.error}<div class="mt-1 max-w-80 text-xs text-bad">{j.error}</div>{/if}</td>
					<td class="td">
						<div class="h-1.5 overflow-hidden rounded-full bg-raised"><div class="h-full rounded-full bg-accent" style="width:{(100 * j.games_done) / j.params.games}%"></div></div>
						<div class="mt-1 text-xs text-muted">{compact(j.games_done)} / {compact(j.params.games)} games{j.running ? ` · ${j.running} live` : ''}</div>
						{#if rate(j)}<div class="text-xs text-faint">{rate(j)}</div>{/if}
						{#if j.tokens > 0}<div class="text-xs text-faint">{compact(j.tokens)} LLM tokens</div>{/if}
					</td>
					<td class="td text-xs whitespace-nowrap text-faint">{ago(j.created_at)}{#if j.started_at}<br />ran {duration(j.started_at, j.finished_at)}{/if}</td>
					<td class="td text-right">
						{#if j.status === 'queued' || j.status === 'running'}
							<form method="POST" action="?/cancel" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs">Stop</button></form>
						{/if}
					</td>
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan="6">No runs yet. Start training above with a worker running.</td></tr>
			{/each}
		</tbody>
	</table>
</div>
