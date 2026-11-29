<script lang="ts">
	import SeatChip from '$lib/components/SeatChip.svelte';
	import { clock, compact, secs } from '$lib/format';

	let { data } = $props();
	const t = $derived(data.turn);
	type Msg = { role: string; content: string; tool_calls?: { function: { name: string; arguments: string } }[]; name?: string };
	const prompt = $derived((t.prompt ?? []) as Msg[]);

	function pretty(s: string): string {
		const i = s.indexOf('{');
		if (i < 0) return s;
		try {
			return (i > 0 ? s.slice(0, i) + '\n' : '') + JSON.stringify(JSON.parse(s.slice(i)), null, 2);
		} catch {
			return s;
		}
	}
	const roleStyle: Record<string, string> = {
		system: 'text-faint',
		user: 'text-accent',
		assistant: 'text-good',
		tool: 'text-warn'
	};
</script>

<svelte:head><title>Turn {t.idx} · Game #{data.gameId}</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<a href="/games/{data.gameId}" class="text-sm text-muted hover:text-ink">← Game #{data.gameId}</a>
	<h1 class="text-xl font-semibold">Decision at {clock(t.t)}</h1>
	<SeatChip seat={t.seat} name={data.names[t.seat]} href="/agents/{encodeURIComponent(data.names[t.seat])}" />
	<span class="rounded bg-raised px-2 py-0.5 text-xs">{t.brain}</span>
	{#if t.fallback}<span class="rounded bg-warn/20 px-2 py-0.5 text-xs text-warn">scripted fallback</span>{/if}
	{#if t.requests > 0}
		<span class="text-xs text-muted">
			{compact(t.prompt_tokens)} prompt ({compact(t.cached_tokens)} cached) · {compact(t.completion_tokens)} output · {t.requests}
			request{t.requests === 1 ? '' : 's'} · {secs(t.latency_ms)}
		</span>
	{/if}
	<span class="ml-auto flex gap-2">
		<a class="btn {data.nav.prev == null ? 'pointer-events-none opacity-40' : ''}" href="/games/{data.gameId}/turns/{data.nav.prev}">← Prev</a>
		<a class="btn {data.nav.next == null ? 'pointer-events-none opacity-40' : ''}" href="/games/{data.gameId}/turns/{data.nav.next}">Next →</a>
	</span>
</div>

{#if t.error}<div class="card mb-4 border-bad/50 p-3 text-sm text-bad">Error: {t.error}</div>{/if}

<div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_420px]">
	<section class="min-w-0 space-y-3">
		{#if prompt.length === 0}
			<div class="card p-4 text-sm text-muted">Scripted brain: no prompt. The decision is on the right.</div>
		{/if}
		{#each prompt as m, i}
			<details class="card" open={m.role !== 'system'}>
				<summary class="cursor-pointer px-4 py-2 text-xs font-semibold tracking-wide uppercase {roleStyle[m.role] ?? 'text-muted'}">
					{m.role}{m.name ? ` · ${m.name}` : ''}{i === 1 ? ' · situation' : ''}
				</summary>
				{#if m.content}
					<pre class="max-h-[32rem] overflow-auto border-t border-line px-4 py-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">{m.role === 'system' ? m.content : pretty(m.content)}</pre>
				{/if}
				{#each m.tool_calls ?? [] as c}
					<div class="border-t border-line px-4 py-3">
						<div class="text-xs font-medium text-good">→ {c.function.name}</div>
						<pre class="mt-1 overflow-auto font-mono text-xs whitespace-pre-wrap">{pretty(c.function.arguments)}</pre>
					</div>
				{/each}
			</details>
		{/each}
		{#if t.response}
			<details class="card">
				<summary class="cursor-pointer px-4 py-2 text-xs font-semibold tracking-wide text-muted uppercase">Raw model output</summary>
				<pre class="overflow-auto border-t border-line px-4 py-3 font-mono text-xs whitespace-pre-wrap">{t.response}</pre>
			</details>
		{/if}
	</section>
	<aside>
		<div class="card lg:sticky lg:top-20">
			<h2 class="border-b border-line px-4 py-2 text-xs font-semibold tracking-wide text-muted uppercase">Decision</h2>
			{#if t.decision}
				<pre class="max-h-[70vh] overflow-auto px-4 py-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">{JSON.stringify(t.decision, null, 2)}</pre>
			{:else}
				<p class="p-4 text-sm text-muted">No decision (the turn failed).</p>
			{/if}
		</div>
	</aside>
</div>
