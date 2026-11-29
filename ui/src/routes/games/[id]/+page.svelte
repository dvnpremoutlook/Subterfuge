<script lang="ts">
	import { untrack } from 'svelte';
	import MapView from '$lib/components/MapView.svelte';
	import SeatChip from '$lib/components/SeatChip.svelte';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { eventText } from '$lib/events';
	import { clock, compact, duration } from '$lib/format';
	import { seatColor } from '$lib/seats';
	import type { Feed, Frame, GameEvent, MapInfo, Message, Pact, TurnMeta } from '$lib/types';

	let { data } = $props();
	const g = $derived(data.game);
	const map = $derived(g.map as MapInfo);
	const names = $derived(data.seats.map((s) => s.agent));
	const name = (p: number) => (p < 0 ? 'everyone' : (names[p] ?? `P${p}`));
	const victory = $derived(g.victory ?? 200);

	let frames = $state<Frame[]>([]);
	let events = $state<GameEvent[]>([]);
	let messages = $state<Message[]>([]);
	let pacts = $state<Pact[]>([]);
	let turns = $state<TurnMeta[]>([]);
	let live = $state<Feed['game'] | null>(null);
	let idx = $state(0);
	let follow = $state(true);
	let playing = $state(false);
	let speed = $state(4); // frames per second
	let spoilers = $state(false);
	let tab = $state<'chat' | 'pacts' | 'events' | 'decisions'>('chat');
	let loading = $state(true);

	const status = $derived(live?.status ?? g.status);
	const frame = $derived(frames[idx] ?? null);
	const now = $derived(spoilers ? Infinity : (frame?.t ?? 0));

	async function pull() {
		const fh = frames.length ? frames[frames.length - 1].t : -1;
		const ev = events.length ? events[events.length - 1].seq : -1;
		const msg = messages.length ? messages[messages.length - 1].id : 0;
		const tx = turns.length ? turns[turns.length - 1].idx : -1;
		const r = await fetch(`/api/games/${g.id}/feed?fh=${fh}&ev=${ev}&msg=${msg}&tx=${tx}`);
		if (!r.ok) return;
		const f: Feed = await r.json();
		const atEnd = idx >= frames.length - 1;
		if (f.frames.length) frames = [...frames, ...f.frames];
		if (f.events.length) events = [...events, ...f.events];
		if (f.messages.length) messages = [...messages, ...f.messages];
		if (f.turns.length) turns = [...turns, ...f.turns];
		pacts = f.pacts;
		live = f.game;
		if ((follow && atEnd) || loading) idx = loading && f.game.status !== 'running' ? 0 : frames.length - 1;
		loading = false;
	}

	// Reload when the game changes; untrack so the effect depends on the id only
	// (pull reads and writes the feed state).
	$effect(() => {
		void g.id;
		untrack(() => {
			frames = [];
			events = [];
			messages = [];
			pacts = [];
			turns = [];
			idx = 0;
			loading = true;
			pull();
		});
	});

	$effect(() => {
		if (status !== 'running') return;
		const id = setInterval(pull, 2000);
		return () => clearInterval(id);
	});

	$effect(() => {
		if (!playing) return;
		const id = setInterval(() => {
			if (idx < frames.length - 1) idx++;
			else if (status !== 'running') playing = false;
		}, 1000 / speed);
		return () => clearInterval(id);
	});

	const shownMsgs = $derived(messages.filter((m) => m.t <= now));
	const shownEvents = $derived(events.filter((e) => e.t <= now && e.type !== 'message' && e.type !== 'offer' && e.type !== 'hire'));
	const shownTurns = $derived(turns.filter((t) => t.t <= now));
	const usage = $derived(
		turns.reduce(
			(a, t) => ({ prompt: a.prompt + t.prompt_tokens, output: a.output + t.completion_tokens, cached: a.cached + t.cached_tokens, n: a.n + (t.llm ? 1 : 0) }),
			{ prompt: 0, output: 0, cached: 0, n: 0 }
		)
	);
	// A pact's state as of the replay time (its final status once that time has passed).
	const pactState = (k: Pact) => {
		if (spoilers) return k.status;
		const signed = k.status === 'active' || k.status === 'ended' || k.status === 'broken';
		if (signed && k.started_at <= now) {
			const end =
				k.status === 'broken'
					? (events.find((e) => e.type === 'pact_broken' && e.data.pact === k.id)?.t ?? k.ends_at)
					: k.status === 'ended'
						? k.ends_at
						: Infinity;
			return now >= end ? k.status : 'active';
		}
		if (!signed && now >= k.proposed_at + 24) return k.status; // rejected / expired / cancelled
		return 'proposed';
	};
	const shownPacts = $derived(pacts.filter((k) => k.proposed_at <= now));
	const pactColor: Record<string, string> = { active: 'text-good', broken: 'text-bad', ended: 'text-muted', proposed: 'text-warn' };

	const standings = $derived(
		data.seats
			.map((s) => ({ ...s, cur: frame?.players[s.seat] }))
			.sort((a, b) => (b.cur?.[0] ?? 0) - (a.cur?.[0] ?? 0))
	);

	function key(e: KeyboardEvent) {
		if ((e.target as HTMLElement).tagName === 'INPUT') return;
		if (e.key === ' ') {
			e.preventDefault();
			playing = !playing;
		} else if (e.key === 'ArrowRight') idx = Math.min(frames.length - 1, idx + (e.shiftKey ? 24 : 1));
		else if (e.key === 'ArrowLeft') idx = Math.max(0, idx - (e.shiftKey ? 24 : 1));
	}
</script>

<svelte:window onkeydown={key} />
<svelte:head><title>Game #{g.id} · Tidebound</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2">
	<h1 class="text-xl font-semibold">Game #{g.id}</h1>
	<StatusBadge {status} />
	<span class="text-sm text-muted">seed {g.seed}</span>
	{#if g.job_id}<a href="/games?job={g.job_id}" class="text-sm text-muted hover:text-ink">run: {g.job_label || `#${g.job_id}`}</a>{/if}
	{#if g.binding}<span class="rounded border border-line px-1.5 text-xs text-muted">binding pacts</span>{/if}
	<span class="text-sm text-muted">{duration(g.started_at, g.finished_at)} wall time</span>
	{#if usage.n > 0}
		<a href="/usage" class="text-sm text-muted hover:text-ink" title="{usage.n} LLM decisions · {compact(usage.cached)} prompt tokens from cache"
			>LLM {compact(usage.prompt)} in · {compact(usage.output)} out</a
		>
	{/if}
	{#if (live?.winner ?? g.winner) != null}
		<span class="ml-auto text-sm">Winner: <SeatChip seat={live?.winner ?? g.winner} name={name(live?.winner ?? g.winner)} winner /> · {live?.reason ?? g.reason}</span>
	{/if}
</div>
{#if live?.error ?? g.error}<div class="card mb-4 border-bad/50 p-3 text-sm text-bad">{live?.error ?? g.error}</div>{/if}

<div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_380px]">
	<section class="min-w-0">
		<div class="card p-3">
			{#if loading}
				<div class="grid aspect-square place-items-center text-sm text-muted">Loading replay…</div>
			{:else}
				<MapView {map} {frame} {names} />
			{/if}
			<div class="mt-3 flex flex-wrap items-center gap-3">
				<button class="btn w-20 justify-center" onclick={() => (playing = !playing)} disabled={frames.length < 2}>
					{playing ? '❚❚ Pause' : '▶ Play'}
				</button>
				<input
					type="range"
					class="min-w-40 flex-1 accent-accent"
					min="0"
					max={Math.max(0, frames.length - 1)}
					bind:value={idx}
					oninput={() => (follow = idx >= frames.length - 1)}
					aria-label="Game time"
				/>
				<span class="w-24 text-right font-mono text-sm">{clock(frame?.t ?? 0)}</span>
				<select class="input w-auto" bind:value={speed} aria-label="Playback speed">
					<option value={2}>2 h/s</option><option value={4}>4 h/s</option><option value={12}>12 h/s</option><option value={48}>48 h/s</option>
				</select>
				{#if status === 'running'}
					<label class="flex items-center gap-1.5 text-sm text-muted"><input type="checkbox" bind:checked={follow} class="accent-accent" /> Follow live</label>
				{/if}
			</div>
			<p class="mt-2 text-xs text-faint">Space plays/pauses · ←/→ step one frame (Shift: a day) · hover ports and ships for details</p>
		</div>

		<div class="card mt-4 overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="border-b border-line"><tr><th class="th">Seat</th><th class="th">Kind</th><th class="th w-1/3">Ore</th><th class="th text-right">Ports</th><th class="th text-right">Ore/day</th></tr></thead>
				<tbody>
					{#each standings as s}
						<tr class="border-b border-line/60 last:border-0 {s.cur && !s.cur[3] ? 'opacity-50' : ''}">
							<td class="td"><SeatChip seat={s.seat} name={s.agent} winner={s.seat === (live?.winner ?? g.winner) && idx === frames.length - 1} href="/agents/{encodeURIComponent(s.agent)}" /></td>
							<td class="td text-muted">{s.kind}{s.cur && !s.cur[3] ? ' · out' : ''}</td>
							<td class="td">
								<div class="flex items-center gap-2">
									<div class="h-1.5 flex-1 overflow-hidden rounded-full bg-raised">
										<div class="h-full rounded-full" style="width:{Math.min(100, (100 * (s.cur?.[0] ?? 0)) / victory)}%;background:{seatColor(s.seat)}"></div>
									</div>
									<span class="w-10 text-right font-mono text-xs">{Math.round(s.cur?.[0] ?? 0)}</span>
								</div>
							</td>
							<td class="td text-right text-muted">{s.cur?.[1] ?? '–'}</td>
							<td class="td text-right text-muted">+{s.cur?.[2] ?? 0}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>

	<aside class="card flex max-h-[calc(100vh-7rem)] min-h-96 flex-col lg:sticky lg:top-20">
		<div class="flex border-b border-line text-sm" role="tablist">
			{#each [['chat', `Chat ${shownMsgs.length}`], ['pacts', `Pacts ${shownPacts.length}`], ['events', 'Events'], ['decisions', `Decisions ${shownTurns.length}`]] as [k, label]}
				<button
					role="tab"
					aria-selected={tab === k}
					class="flex-1 px-2 py-2.5 whitespace-nowrap {tab === k ? 'border-b-2 border-accent text-ink' : 'text-muted hover:text-ink'}"
					onclick={() => (tab = k as typeof tab)}>{label}</button
				>
			{/each}
		</div>
		<label class="flex items-center gap-1.5 border-b border-line px-3 py-1.5 text-xs text-muted">
			<input type="checkbox" bind:checked={spoilers} class="accent-accent" /> Show everything (not just up to {clock(frame?.t ?? 0)})
		</label>
		<div class="flex-1 overflow-y-auto p-3 text-sm">
			{#if tab === 'chat'}
				{#each [...shownMsgs].reverse() as m (m.id)}
					<div class="border-b border-line/50 py-2 last:border-0">
						<div class="flex flex-wrap items-center gap-1 text-xs text-muted">
							<span class="font-mono">{clock(m.t)}</span>
							<SeatChip seat={m.sender} name={name(m.sender)} />→
							{#if m.recipient < 0}<span>everyone</span>{:else}<SeatChip seat={m.recipient} name={name(m.recipient)} />{/if}
							{#if m.kind !== 'text'}<span class="rounded bg-raised px-1.5 text-[11px] text-ink">{m.kind}{m.pact ? ` #${m.pact}` : ''}</span>{/if}
						</div>
						{#if m.text}<p class="mt-1 break-words">{m.text}</p>{/if}
					</div>
				{:else}
					<p class="text-muted">No messages yet.</p>
				{/each}
			{:else if tab === 'pacts'}
				{#each [...shownPacts].reverse() as k (k.id)}
					{@const st = pactState(k)}
					<div class="border-b border-line/50 py-2 last:border-0">
						<div class="flex flex-wrap items-center gap-1">
							<span class="text-xs text-muted">#{k.id}</span>
							<SeatChip seat={k.a} name={name(k.a)} />&amp;<SeatChip seat={k.b} name={name(k.b)} />
							<span class="ml-auto text-xs font-medium {pactColor[st] ?? 'text-muted'}">{st}</span>
						</div>
						<div class="mt-0.5 text-xs text-muted">
							{k.hours} h · proposed {clock(k.proposed_at)}{#if k.started_at > 0 && k.started_at <= now} · signed {clock(k.started_at)}{/if}
							{#if st === 'broken'} · broken by {name(k.broken_by)}{/if}
							{#if k.withdrawn_by >= 0 && spoilers} · notice by {name(k.withdrawn_by)}{/if}
						</div>
					</div>
				{:else}
					<p class="text-muted">No pacts yet.</p>
				{/each}
			{:else if tab === 'events'}
				<ol class="space-y-1.5">
					{#each [...shownEvents].reverse().slice(0, 400) as e (e.seq)}
						<li class="flex gap-2"><span class="shrink-0 font-mono text-xs text-faint">{clock(e.t)}</span><span>{@html eventText(e, name)}</span></li>
					{:else}
						<li class="text-muted">Nothing yet.</li>
					{/each}
				</ol>
			{:else}
				{#each [...shownTurns].reverse() as t (t.idx)}
					<a href="/games/{g.id}/turns/{t.idx}" class="flex items-center gap-2 border-b border-line/50 py-2 last:border-0 hover:bg-raised/50">
						<span class="font-mono text-xs text-faint">{clock(t.t)}</span>
						<SeatChip seat={t.seat} name={name(t.seat)} />
						<span class="text-xs text-muted">{t.stance ?? ''}</span>
						{#if t.betray > 0}<span class="text-xs font-medium text-bad">betray</span>{/if}
						<span class="ml-auto flex gap-1 text-[11px]">
							{#if t.llm}<span class="text-faint" title="prompt / output tokens">{compact(t.prompt_tokens)}/{compact(t.completion_tokens)}</span><span class="rounded bg-accent/20 px-1.5 text-accent">LLM</span>{/if}
							{#if t.fallback}<span class="rounded bg-warn/20 px-1.5 text-warn">fallback</span>{/if}
							{#if t.error}<span class="rounded bg-bad/20 px-1.5 text-bad">error</span>{/if}
						</span>
					</a>
				{:else}
					<p class="text-muted">{status === 'running' ? 'No decisions yet.' : 'No diplomat seats in this game.'}</p>
				{/each}
			{/if}
		</div>
	</aside>
</div>
