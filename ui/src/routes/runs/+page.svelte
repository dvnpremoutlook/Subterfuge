<script lang="ts">
	import { untrack } from 'svelte';
	import { enhance } from '$app/forms';
	import { invalidateAll } from '$app/navigation';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { ago, compact, duration } from '$lib/format';
	import { seatColor } from '$lib/seats';

	let { data, form } = $props();

	const PERSONAS = ['strategist', 'opportunist', 'loyal', 'paranoid'];
	const PRESETS: Record<string, string[]> = {
		'LLM vs scripted': [...PERSONAS.map((p) => `llm-${p}`), ...PERSONAS.map((p) => `dip-${p}`)],
		'All LLM': [...PERSONAS.map((p) => `llm-${p}`), 'llm-strategist', 'llm-opportunist'],
		'All scripted': [...PERSONAS.map((p) => `dip-${p}`), ...PERSONAS.map((p) => `dip-${p}`)]
	};
	// Start from the seats of a rejected submission, else a preset (read once).
	const prior = untrack(() => String(form?.values?.seats ?? '').split(/[\s,]+/).filter(Boolean));
	let seats = $state<string[]>(prior.length ? prior : [...PRESETS['LLM vs scripted']]);
	let adding = $state('');
	const hasLLM = $derived(seats.some((s) => s.startsWith('llm-')));

	$effect(() => {
		if (!data.jobs.some((j) => j.status === 'queued' || j.status === 'running')) return;
		const id = setInterval(() => invalidateAll(), 3000);
		return () => clearInterval(id);
	});
</script>

<svelte:head><title>Runs · Tidebound</title></svelte:head>

<div class="grid gap-6 lg:grid-cols-[400px_minmax(0,1fr)]">
	<section>
		<h1 class="mb-3 text-xl font-semibold">New run</h1>
		<form method="POST" action="?/create" use:enhance class="card space-y-4 p-4">
			{#if form?.errors}
				<ul class="rounded-md border border-bad/50 p-2 text-sm text-bad">{#each form.errors as e}<li>{e}</li>{/each}</ul>
			{/if}
			{#if form?.created}<p class="rounded-md border border-good/40 p-2 text-sm text-good">Queued. A worker will pick it up.</p>{/if}
			<label class="block"><span class="label">Label</span><input name="label" class="input" placeholder="e.g. strategist vs reputations" value={form?.values?.label ?? ''} /></label>

			<div>
				<span class="label">Seats ({seats.length})</span>
				<input type="hidden" name="seats" value={seats.join(',')} />
				<div class="flex flex-wrap gap-1.5">
					{#each seats as s, i}
						<span class="inline-flex items-center gap-1.5 rounded-md border border-line bg-raised py-1 pr-1 pl-2 text-xs">
							<span class="size-2 rounded-full" style="background:{seatColor(i)}"></span>{s}
							<button type="button" class="rounded px-1 text-muted hover:text-bad" aria-label="Remove {s}" onclick={() => seats.splice(i, 1)}>✕</button>
						</span>
					{/each}
				</div>
				<div class="mt-2 flex gap-2">
					<select class="input" bind:value={adding} aria-label="Seat to add">
						<option value="">Add a seat…</option>
						{#each data.seatNames as n}<option value={n}>{n}</option>{/each}
					</select>
					<button type="button" class="btn" disabled={!adding || seats.length >= 10} onclick={() => { seats.push(adding); adding = ''; }}>Add</button>
					<button type="button" class="btn" title="Add a versioned LLM seat" disabled={seats.length >= 10} onclick={() => { const n = prompt('Versioned seat, e.g. llm-strategist@v1 or llm-strategist@base'); if (n) seats.push(n.trim()); }}>@</button>
				</div>
				<div class="mt-2 flex flex-wrap gap-1.5">
					{#each Object.entries(PRESETS) as [k, v]}
						<button type="button" class="rounded-md px-2 py-0.5 text-xs text-accent hover:bg-raised" onclick={() => (seats = [...v])}>{k}</button>
					{/each}
				</div>
			</div>

			<div class="grid grid-cols-3 gap-3">
				<label><span class="label">Games</span><input name="games" type="number" min="1" class="input" value={form?.values?.games ?? (hasLLM ? 5 : 50)} /></label>
				<label><span class="label">First seed</span><input name="seed" type="number" class="input" value={form?.values?.seed ?? 1} /></label>
				<label title="Hours of game time between replay frames"><span class="label">Frame h</span><input name="frame_every_h" type="number" step="0.5" min="0.5" class="input" value={form?.values?.frame_every_h ?? 1} /></label>
			</div>
			<div class="grid grid-cols-2 gap-3">
				<label>
					<span class="label">Tuned archive</span>
					<select name="archive" class="input">
						<option value="">Default genome</option>
						{#each data.archives as a}<option value={a} selected={form?.values?.archive === a}>{a}</option>{/each}
					</select>
				</label>
				<label title="Chance a diplomat starts on a random archive elite"><span class="label">Variety</span><input name="variety" type="number" step="0.05" min="0" max="1" class="input" value={form?.values?.variety ?? 0.3} /></label>
			</div>
			<div class="flex flex-wrap gap-x-5 gap-y-2 text-sm">
				<label class="flex items-center gap-2"><input type="checkbox" name="binding" class="accent-accent" /> Binding pacts</label>
				<label class="flex items-center gap-2"><input type="checkbox" name="reflect" class="accent-accent" checked={hasLLM} /> LLM writes lessons</label>
			</div>
			<fieldset class="rounded-md border border-line p-3">
				<legend class="px-1 text-xs font-medium text-muted uppercase">Live RL</legend>
				<label class="flex items-center gap-2 text-sm"><input type="checkbox" name="rl" class="accent-accent" /> LLM seats sample candidates scored by playouts</label>
				<div class="mt-2 grid grid-cols-3 gap-3">
					<label><span class="label">Group</span><input name="rl_group" type="number" min="2" max="16" value="4" class="input" /></label>
					<label><span class="label">Playouts</span><input name="rl_rollouts" type="number" min="1" max="32" value="4" class="input" /></label>
					<label title="Only seats with this version learn (e.g. v2); blank = every llm seat except @base"><span class="label">Learner</span><input name="rl_version" class="input" placeholder="v0" /></label>
				</div>
				<label class="mt-2 flex items-center gap-2 text-sm"><input type="checkbox" name="lora" class="accent-accent" /> The model server has an adapter loaded (@base seats switch it off)</label>
				<p class="mt-1 text-xs text-faint">Name seats like llm-strategist@v1 or llm-strategist@base. scripts/rl_loop.sh queues these runs for you.</p>
			</fieldset>
			<label class="block">
				<span class="label">Config overrides (key=value per line)</span>
				<textarea name="set" rows="2" class="input font-mono" placeholder="ship_speed=1.5">{form?.values?.set ?? ''}</textarea>
			</label>
			{#if hasLLM}<p class="text-xs text-muted">LLM seats use the worker's model settings (<code>-llm-url</code>, <code>-llm-model</code>). Expect tens of minutes per game.</p>{/if}
			<button class="btn btn-primary w-full justify-center">Queue run</button>
		</form>
	</section>

	<section class="min-w-0">
		<h2 class="mb-3 text-xl font-semibold">Runs</h2>
		<div class="card overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="border-b border-line"><tr><th class="th">Run</th><th class="th">Status</th><th class="th w-40">Progress</th><th class="th">Seats</th><th class="th">When</th><th class="th"></th></tr></thead>
				<tbody>
					{#each data.jobs as j (j.id)}
						<tr class="border-b border-line/60 align-top last:border-0 hover:bg-raised/50">
							<td class="td"><a href="/games?job={j.id}" class="text-accent hover:underline">#{j.id}</a><div class="max-w-40 truncate text-xs text-muted">{j.label}</div></td>
							<td class="td"><StatusBadge status={j.status} />{#if j.worker}<div class="mt-1 text-xs text-faint">{j.worker}</div>{/if}</td>
							<td class="td">
								<div class="h-1.5 overflow-hidden rounded-full bg-raised"><div class="h-full rounded-full bg-accent" style="width:{(100 * j.games_done) / j.params.games}%"></div></div>
								<div class="mt-1 text-xs text-muted">{j.games_done} / {j.params.games}{j.running ? ` · ${j.running} live` : ''}</div>
								{#if j.tokens > 0}<div class="text-xs text-faint">{compact(j.tokens)} LLM tokens</div>{/if}
							</td>
							<td class="td text-xs text-muted"><div class="max-w-72">{j.params.seats.join(', ')}</div>
								{#if j.error}<div class="mt-1 text-bad">{j.error}</div>{/if}</td>
							<td class="td text-xs whitespace-nowrap text-faint">{ago(j.created_at)}{#if j.started_at}<br />ran {duration(j.started_at, j.finished_at)}{/if}</td>
							<td class="td text-right">
								{#if j.status === 'queued' || j.status === 'running'}
									<form method="POST" action="?/cancel" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs">Cancel</button></form>
								{:else}
									<form method="POST" action="?/retry" use:enhance><input type="hidden" name="id" value={j.id} /><button class="btn text-xs">Run again</button></form>
								{/if}
							</td>
						</tr>
					{:else}
						<tr><td class="td text-muted" colspan="6">No runs yet. Queue one, then start a worker: <code class="font-mono text-xs">go run ./cmd/tideworker</code></td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>
</div>
