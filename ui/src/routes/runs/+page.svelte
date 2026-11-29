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
</script>

<svelte:head><title>Runs · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Runs</h1>
<p class="mb-4 max-w-2xl text-sm text-muted">
	Every game seats all ten agents. They talk through the LLM, and the shared tactics network learns after every game.
</p>

<form method="POST" action="?/create" use:enhance class="card mb-6 flex max-w-md flex-wrap items-end gap-3 p-4">
	<label class="min-w-32 flex-1"><span class="label">Games</span>
		<input name="games" type="number" min="1" max="10000" class="input" value={form?.games ?? 10} /></label>
	<button class="btn btn-primary">Start</button>
	{#if form?.error}<p class="w-full text-sm text-bad">{form.error}</p>{/if}
	{#if form?.created}<p class="w-full text-sm text-good">Queued {form.created} games. A running worker picks them up.</p>{/if}
</form>

<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line"><tr><th class="th">Run</th><th class="th">Status</th><th class="th w-48">Progress</th><th class="th">When</th><th class="th"></th></tr></thead>
		<tbody>
			{#each data.jobs as j (j.id)}
				<tr class="border-b border-line/60 align-top last:border-0 hover:bg-raised/50">
					<td class="td"><a href="/games?job={j.id}" class="text-accent hover:underline">#{j.id}</a>
						{#if j.label}<div class="max-w-40 truncate text-xs text-muted">{j.label}</div>{/if}</td>
					<td class="td"><StatusBadge status={j.status} />
						{#if j.error}<div class="mt-1 max-w-80 text-xs text-bad">{j.error}</div>{/if}</td>
					<td class="td">
						<div class="h-1.5 overflow-hidden rounded-full bg-raised"><div class="h-full rounded-full bg-accent" style="width:{(100 * j.games_done) / j.params.games}%"></div></div>
						<div class="mt-1 text-xs text-muted">{j.games_done} / {j.params.games} games{j.running ? ` · ${j.running} live` : ''}</div>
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
				<tr><td class="td text-muted" colspan="5">No runs yet. Start one above with a worker running.</td></tr>
			{/each}
		</tbody>
	</table>
</div>
