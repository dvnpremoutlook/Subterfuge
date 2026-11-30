<script lang="ts">
	import { enhance } from '$app/forms';
	import { invalidateAll } from '$app/navigation';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { ago, compact, duration } from '$lib/format';

	let { data, form } = $props();

	// refresh while anything runs, and every 5 s for the worker/LLM status
	$effect(() => {
		const busy = data.jobs.some((j) => j.status === 'queued' || j.status === 'running');
		const id = setInterval(() => invalidateAll(), busy ? 3000 : 5000);
		return () => clearInterval(id);
	});
	type W = { name: string; job_id: number | null; cores: number; llm_url: string; llm_model: string; llm_ok: boolean; llm_error: string; checked_ago: number | null; training: boolean | null };
	const workers = $derived(data.workers as unknown as W[]);
	const llmWorker = $derived(workers.find((w) => w.llm_ok));
	const llmReady = $derived(!!llmWorker);
	const busyTraining = $derived(workers.length > 0 && workers.every((w) => w.job_id && w.training));
	const queuedTraining = $derived(data.jobs.some((j) => j.params.train && (j.status === 'queued' || j.status === 'running')));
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

<section class="card mb-6 p-4" aria-label="When the LLM is used">
	<div class="flex flex-wrap items-start gap-x-8 gap-y-3">
		<div class="min-w-64 flex-1">
			<h2 class="font-semibold">When the LLM is used</h2>
			<ul class="mt-2 space-y-1 text-sm">
				<li><b>Train</b> <span class="text-muted">never: the networks decide everything; it runs on the worker's CPU cores, with or without a model server.</span></li>
				<li><b>Play</b> <span class="text-muted">without voice: never; agents make pacts and betray in silence, each game takes seconds.</span></li>
				<li><b>Play with LLM voice</b> <span class="text-muted">only: the LLM writes the chat for the networks' decisions (it can't change them). Needs a running model server the worker can reach; a few minutes per game.</span></li>
			</ul>
			<p class="mt-2 text-xs text-faint">A worker runs one job at a time, so voiced games queued behind a training run wait for it to finish (or stop it, or start a second worker).</p>
		</div>
		<div class="min-w-64 flex-1">
			<h3 class="label">Status now</h3>
			{#if workers.length === 0}
				<p class="text-sm text-bad">No worker running. Nothing will start until one is: <code class="font-mono text-xs">go run ./cmd/tideworker</code></p>
			{:else}
				<ul class="space-y-2 text-sm">
					{#each workers as w}
						<li>
							<div><span class="font-medium">Worker {w.name}</span> <span class="text-muted">· {w.job_id ? `running #${w.job_id}${w.training ? ' (training)' : ''}` : 'idle'} · {w.cores} cores for training</span></div>
							{#if w.llm_ok}
								<div class="text-good">LLM ready: {w.llm_model} at {w.llm_url}</div>
							{:else}
								<div class="text-warn">LLM not reachable at {w.llm_url}</div>
								<div class="text-xs break-words text-faint">{w.llm_error}</div>
							{/if}
						</li>
					{/each}
				</ul>
				{#if !llmReady}
					<p class="mt-2 text-xs text-muted">To use the voice: start the model server (<code class="font-mono">docker start tide-llm</code>) and run the worker with <code class="font-mono">-llm-url http://127.0.0.1:8081/v1 -llm-model gpt-oss</code>. Training and silent games don't need it.</p>
				{/if}
			{/if}
		</div>
	</div>
</section>

<div class="mb-6 grid gap-4 md:grid-cols-2">
	<form method="POST" action="?/train" use:enhance class="card space-y-3 p-4">
		<h2 class="font-semibold">Train</h2>
		<p class="text-xs text-muted">Self-play: the current networks against themselves and past versions (no scripted players), on every CPU core the worker has. Nothing is recorded but the networks; progress is on the Learning page.</p>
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
			<label class="flex items-center gap-2 pb-2 text-sm {llmReady ? '' : 'text-faint'}" title={llmReady ? 'The LLM writes the chat' : 'No LLM reachable right now (see above)'}>
				<input type="checkbox" name="voice" class="accent-accent" disabled={!llmReady} /> LLM voice{llmReady ? '' : ' (unavailable)'}
			</label>
			<button class="btn btn-primary">Play</button>
		</div>
		{#if form?.play && form?.error}<p class="text-sm text-bad">{form.error}</p>{/if}
		{#if form?.play && form?.created}<p class="text-sm text-good">Queued {form.created} games.</p>{/if}
		{#if busyTraining || queuedTraining}<p class="text-xs text-warn">A training run is {busyTraining ? 'running' : 'queued'}; played games start after it.</p>{/if}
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
						<div class="flex justify-end gap-1">
							{#if j.status === 'queued' || j.status === 'running'}
								<form method="POST" action="?/pause" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs" title="Stop after the game in progress; resume later from where it stopped">Pause</button></form>
							{:else if j.status === 'paused'}
								<form method="POST" action="?/resume" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs" title="Queue it again to continue from {j.games_done} games">Resume</button></form>
							{/if}
							{#if j.status === 'queued' || j.status === 'running' || j.status === 'paused'}
								<form method="POST" action="?/cancel" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs" title="Stop for good">Stop</button></form>
							{/if}
						</div>
					</td>
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan="6">No runs yet. Start training above with a worker running.</td></tr>
			{/each}
		</tbody>
	</table>
</div>
