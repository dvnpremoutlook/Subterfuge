<script lang="ts">
	import { clock } from '$lib/format';

	let { data } = $props();
	const g = $derived(data.group);
	type Cand = { text: string; reasoning?: string; decision?: unknown; error?: string; reward: number; rewards?: number[] };
	const cands = $derived(
		(g.candidates as Cand[]).map((c, i) => ({ ...c, i })).sort((a, b) => b.reward - a.reward)
	);
	const top = $derived(Math.max(1e-9, ...cands.map((c) => Math.max(0, c.reward))));
	type Msg = { role: string; content: string };
	const situation = $derived(() => {
		const u = ((g.prompt as Msg[]).find((m) => m.role === 'user')?.content ?? '').split('\n');
		try {
			return JSON.stringify(JSON.parse(u.slice(1).join('\n').split('\n\nThis turn')[0]), null, 2);
		} catch {
			return u.join('\n');
		}
	});
</script>

<svelte:head><title>RL group #{g.id} · Tidebound</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<a href="/rl" class="text-sm text-muted hover:text-ink">← RL</a>
	<h1 class="text-xl font-semibold">Decision group #{g.id}</h1>
	<span class="text-sm text-muted">{g.agent} · <a class="hover:text-ink" href="/games/{g.game_id}">game #{g.game_id}</a> at {clock(g.t)}</span>
	<span class="text-sm text-muted">mean {g.reward_mean.toFixed(3)} · spread {g.reward_std.toFixed(3)}</span>
	{#if g.trained_in}<span class="rounded bg-good/20 px-2 py-0.5 text-xs text-good">trained into v{g.trained_in}</span>{/if}
</div>

<div class="space-y-3">
	{#each cands as c (c.i)}
		<section class="card p-4 {c.i === g.chosen ? 'border-accent/70' : ''}">
			<div class="flex flex-wrap items-center gap-3">
				<span class="text-sm font-semibold">Candidate {c.i + 1}</span>
				{#if c.i === g.chosen}<span class="rounded bg-accent/20 px-2 py-0.5 text-xs text-accent">played</span>{/if}
				{#if c.error}<span class="rounded bg-bad/20 px-2 py-0.5 text-xs text-bad">unusable</span>{/if}
				<div class="flex min-w-40 flex-1 items-center gap-2">
					<div class="h-1.5 flex-1 overflow-hidden rounded-full bg-raised">
						<div class="h-full rounded-full {c.reward >= g.reward_mean ? 'bg-good' : 'bg-bad'}" style="width:{(100 * Math.max(0, c.reward)) / top}%"></div>
					</div>
					<span class="w-14 text-right font-mono text-sm">{c.reward.toFixed(3)}</span>
				</div>
				{#if c.rewards}<span class="text-xs text-faint" title="score in each playout">playouts {c.rewards.map((r) => r.toFixed(2)).join(' · ')}</span>{/if}
			</div>
			{#if c.reasoning}
				<details class="mt-2"><summary class="cursor-pointer text-xs text-muted">Reasoning</summary><pre class="mt-1 font-mono text-xs whitespace-pre-wrap text-muted">{c.reasoning}</pre></details>
			{/if}
			<pre class="mt-2 overflow-auto font-mono text-xs whitespace-pre-wrap">{c.decision ? JSON.stringify(c.decision, null, 2) : c.text}</pre>
			{#if c.error}<p class="mt-1 text-xs text-bad">{c.error}</p>{/if}
		</section>
	{/each}
	<details class="card">
		<summary class="cursor-pointer px-4 py-2 text-sm text-muted">Situation the candidates answered</summary>
		<pre class="max-h-[32rem] overflow-auto border-t border-line px-4 py-3 font-mono text-xs whitespace-pre-wrap">{situation()}</pre>
	</details>
</div>
