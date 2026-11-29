<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { compact, pct, secs } from '$lib/format';

	let { data } = $props();
	const t = $derived(data.totals);
	const tiles = $derived([
		{ label: 'Prompt tokens', value: compact(t.prompt), sub: `${pct(t.prompt ? t.cached / t.prompt : null)} from cache` },
		{ label: 'Output tokens', value: compact(t.output), sub: 'incl. reasoning' },
		{ label: 'LLM decisions', value: compact(t.turns), sub: `${t.requests ? (t.requests / Math.max(1, t.turns)).toFixed(1) : '–'} requests each` },
		{ label: 'Per decision', value: compact(t.turns ? (t.prompt + t.output) / t.turns : 0), sub: `${compact(t.turns ? t.output / t.turns : 0)} output` },
		{ label: 'Model time', value: secs(t.latency), sub: `per decision · ${t.errors} errors` }
	]);
	$effect(() => {
		if (!data.byGame.some((g) => g.status === 'running')) return;
		const id = setInterval(() => invalidateAll(), 5000);
		return () => clearInterval(id);
	});
</script>

<svelte:head><title>Usage · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">LLM usage</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	Token counts reported by the model server for every LLM diplomacy decision, summed over its requests (decisions
	recorded before usage tracking are left out). Cached tokens are
	prompt tokens the server reused from an earlier request instead of processing again. Lessons written after a game are not
	counted.
</p>

{#if t.turns === 0}
	<div class="card p-6 text-sm text-muted">No LLM decisions recorded yet. Queue a run with an <code class="font-mono text-xs">llm-*</code> seat.</div>
{:else}
	<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
		{#each tiles as x}
			<div class="card p-4">
				<div class="text-2xl font-semibold">{x.value}</div>
				<div class="mt-1 text-xs text-muted">{x.label} · {x.sub}</div>
			</div>
		{/each}
	</div>

	<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">By agent</h2>
	<div class="card overflow-x-auto">
		<table class="w-full text-sm">
			<thead class="border-b border-line">
				<tr>
					<th class="th">Agent</th><th class="th text-right">Games</th><th class="th text-right">Decisions</th>
					<th class="th text-right">Prompt / decision</th><th class="th text-right">Cached</th><th class="th text-right">Output / decision</th>
					<th class="th text-right">Requests</th><th class="th text-right">Model time</th><th class="th text-right">Tokens / game</th><th class="th text-right">Errors</th>
				</tr>
			</thead>
			<tbody>
				{#each data.byAgent as a}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="font-medium hover:text-accent" href="/agents/{encodeURIComponent(a.agent)}">{a.agent}</a></td>
						<td class="td text-right text-muted">{a.games}</td>
						<td class="td text-right text-muted">{a.turns}</td>
						<td class="td text-right">{compact(a.prompt)}</td>
						<td class="td text-right text-muted">{pct(a.cache)}</td>
						<td class="td text-right">{compact(a.output)}</td>
						<td class="td text-right text-muted">{a.requests.toFixed(1)}</td>
						<td class="td text-right text-muted">{secs(a.latency)}</td>
						<td class="td text-right font-medium">{compact(a.total / Math.max(1, a.games))}</td>
						<td class="td text-right {a.errors ? 'text-bad' : 'text-muted'}">{a.errors}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>

	<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">Recent games with LLM seats</h2>
	<div class="card overflow-x-auto">
		<table class="w-full text-sm">
			<thead class="border-b border-line">
				<tr>
					<th class="th">Game</th><th class="th">Status</th><th class="th text-right">LLM seats</th><th class="th text-right">Decisions</th>
					<th class="th text-right">Prompt</th><th class="th text-right">Cached</th><th class="th text-right">Output</th>
					<th class="th text-right" title="Output tokens per second of model time">Output tok/s</th><th class="th text-right">Model time</th>
				</tr>
			</thead>
			<tbody>
				{#each data.byGame as g}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="text-accent hover:underline" href="/games/{g.id}">#{g.id}</a></td>
						<td class="td"><StatusBadge status={g.status} /></td>
						<td class="td text-right text-muted">{g.llm_seats}</td>
						<td class="td text-right text-muted">{g.turns}</td>
						<td class="td text-right">{compact(g.prompt)}</td>
						<td class="td text-right text-muted">{pct(g.prompt ? g.cached / g.prompt : null)}</td>
						<td class="td text-right">{compact(g.output)}</td>
						<td class="td text-right text-muted">{g.model_ms ? Math.round(g.output / (g.model_ms / 1000)) : '–'}</td>
						<td class="td text-right text-muted">{secs(g.model_ms)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}
