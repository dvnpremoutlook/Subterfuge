<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import Icon from '$lib/components/Icon.svelte';
	import MapView from '$lib/components/MapView.svelte';
	import RelationsGrid, { type RelUpdate } from '$lib/components/RelationsGrid.svelte';
	import Timeline, { type Marker } from '$lib/components/Timeline.svelte';
	import { specName } from '$lib/icons';
	import SeatChip from '$lib/components/SeatChip.svelte';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { eventIcon, eventSeat, eventText } from '$lib/events';
	import { clock, compact, duration } from '$lib/format';
	import { seatColor } from '$lib/seats';
	import { Replay } from '$lib/replay';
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
	let tab = $state<'chat' | 'pacts' | 'events' | 'decisions' | 'relations'>('chat');
	// map view options
	let viewer = $state(-1); // see as this seat (-1 = everything)
	let followSeat = $state(-1); // keep this seat's capital centred
	let layers = $state({ territory: true, diplomacy: true, effects: true });
	let loading = $state(true);

	// Exact replay: the engine (WebAssembly) re-plays the game from its order
	// log every 0.1 h. Games recorded before order logs, or whose replay does
	// not match the recorded result, use the stored frames instead.
	let replay = null as Replay | null; // not reactive: rv tracks its progress
	let rv = $state(0); // bumped when the replay computes more ticks
	let hour = $state(0); // replay time
	let replayFailed = $state<string | null>(null);
	let lastChunk = -1;
	const exact = $derived(rv >= 0 && replay !== null && !replayFailed);
	const tickH = $derived(Number((g.config as { tick_h?: number } | null)?.tick_h ?? 0.1));
	const replayT = $derived(rv >= 0 && replay ? replay.t : 0);
	const replayEnd = $derived(rv >= 0 && replay ? replay.done : false);

	const status = $derived(live?.status ?? g.status);
	const frame = $derived(exact && rv >= 0 ? replay!.frameAt(hour, tickH, map.w, map.h) : (frames[idx] ?? null));
	const now = $derived(spoilers ? Infinity : (frame?.t ?? 0));
	const atLatest = $derived(exact ? hour >= replayT - 1e-6 : idx >= frames.length - 1);

	function startReplay(orders: unknown[], until: number) {
		const r = new Replay({ seed: String(g.seed), config: g.config, names: map.names, orders, until });
		r.onupdate = () => {
			if (r.error && !replayFailed) failReplay(`The replay engine failed (${r.error}).`);
			if (r.done && r.result) verify(r);
			if (follow && status === 'running') hour = r.t;
			rv++;
		};
		replay = r;
	}

	// A finished replay must reproduce the recorded result, or it isn't trusted.
	function verify(r: Replay) {
		const res = r.result!;
		const winner = live?.winner ?? g.winner;
		const reason = live?.reason ?? g.reason;
		const oreOk = g.status !== 'done' || data.seats.every((s) => s.ore == null || Math.abs((res.ore[s.seat] ?? 0) - s.ore) < 0.05);
		if ((winner ?? -1) !== res.winner || reason !== res.reason || !oreOk)
			failReplay('The exact replay does not match this game (it was probably recorded by an older engine), so this shows the stored frames.');
	}

	function failReplay(why: string) {
		replayFailed = why;
		replay?.destroy();
		replay = null;
		frames = [];
		idx = 0;
		pull();
	}

	onDestroy(() => replay?.destroy());

	async function pull() {
		const wantExact = !replayFailed && (replay !== null || g.order_chunks > 0);
		const fh = frames.length ? frames[frames.length - 1].t : -1;
		const ev = events.length ? events[events.length - 1].seq : -1;
		const msg = messages.length ? messages[messages.length - 1].id : 0;
		const tx = turns.length ? turns[turns.length - 1].idx : -1;
		const r = await fetch(`/api/games/${g.id}/feed?fh=${fh}&ev=${ev}&msg=${msg}&tx=${tx}&oc=${lastChunk}${wantExact ? '&nf=1' : ''}`);
		if (!r.ok) return;
		const f: Feed = await r.json();
		const atEnd = idx >= frames.length - 1;
		if (!replayFailed) {
			const until = f.game.status === 'running' ? f.game.hour : 1e9;
			const orders = f.orders.flatMap((c) => c.data);
			if (f.orders.length) lastChunk = f.orders[f.orders.length - 1].chunk;
			if (!replay && orders.length) startReplay(orders, until);
			else if (replay && (orders.length || f.game.status !== 'running' || until > replay.t)) replay.append(orders, until);
		}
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
			hour = 0;
			replay?.destroy();
			replay = null;
			replayFailed = null;
			lastChunk = -1;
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
		if (exact) {
			// smooth playback: advance game time every animation frame
			let last = performance.now(),
				raf = 0;
			const tick = (now: number) => {
				const dt = (now - last) / 1000;
				last = now;
				hour = Math.min(hour + speed * dt, replayT);
				if (hour >= replayT && replayEnd) playing = false;
				else raf = requestAnimationFrame(tick);
			};
			raf = requestAnimationFrame(tick);
			return () => cancelAnimationFrame(raf);
		}
		const id = setInterval(() => {
			if (idx < frames.length - 1) idx++;
			else if (status !== 'running') playing = false;
		}, 1000 / speed);
		return () => clearInterval(id);
	});

	const shownMsgs = $derived(messages.filter((m) => m.t <= now));
	const shownEvents = $derived(events.filter((e) => e.t <= now && e.type !== 'message' && e.type !== 'offer'));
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

	// --- map overlays, at the frame's time (not affected by "show everything")
	const ft = $derived(frame?.t ?? 0);
	const fxHours = $derived(Math.max(1, Math.min(36, speed * 1.2)));
	const mapEvents = $derived(events.filter((e) => e.t <= ft && ft - e.t <= fxHours));
	const mapMessages = $derived(messages.filter((m) => m.t <= ft && ft - m.t <= fxHours));
	const pactAt = (k: Pact, t: number) => {
		if (!(k.started_at > 0 && k.started_at <= t)) return false;
		const end = k.status === 'broken' ? (events.find((e) => e.type === 'pact_broken' && e.data.pact === k.id)?.t ?? k.ends_at) : k.status === 'active' ? Infinity : k.ends_at;
		return t < end;
	};
	const pactPairs = $derived(pacts.filter((k) => pactAt(k, ft)).map((k) => [k.a, k.b] as [number, number]));
	const sonarRadius = $derived(Number((g.config as { sonar_radius?: number } | null)?.sonar_radius ?? 25));

	// --- timeline: every seat's ore by hour, and the key moments
	const oreKey = $derived(exact ? `${Math.floor(replayT / 6)}|${replayEnd}` : `f${frames.length}`);
	const oreSeries = $derived.by(() => {
		void oreKey;
		const hours: number[] = [];
		const ore: number[][] = names.map(() => []);
		const push = (f: Frame | null) => {
			if (!f) return;
			hours.push(f.t);
			f.players.forEach((p, i) => ore[i]?.push(p[0]));
		};
		if (exact && replay) {
			for (let h = 0; h <= replayT + 1e-9; h += 1) push(replay.tick(Math.round(h / tickH)));
		} else for (const f of frames) push(f);
		return { hours, ore };
	});
	const markers = $derived.by(() => {
		const out: Marker[] = [];
		for (const e of events) {
			const d = e.data as Record<string, number | string>;
			if (e.type === 'capture' && Number(d.from) >= 0) out.push({ t: e.t, kind: 'capture', seat: Number(d.to), label: `${name(Number(d.to))} took port ${d.port} from ${name(Number(d.from))}` });
			else if (e.type === 'pact_broken') out.push({ t: e.t, kind: 'betrayal', seat: Number(d.by), label: `${name(Number(d.by))} betrayed ${name(Number(d.against))}` });
			else if (e.type === 'pact' && d.status === 'active') out.push({ t: e.t, kind: 'pact', seat: Number(d.a), label: `pact: ${name(Number(d.a))} & ${name(Number(d.b))}` });
			else if (e.type === 'eliminated') out.push({ t: e.t, kind: 'eliminated', seat: Number(d.player), label: `${name(Number(d.player))} is out` });
			else if (e.type === 'game_over' && Number(d.winner) >= 0) out.push({ t: e.t, kind: 'win', seat: Number(d.winner), label: `${name(Number(d.winner))} wins` });
		}
		return out;
	});
	const timelineMax = $derived(exact ? (replayEnd ? replayT : Math.max(replayT, g.hour ?? 0)) : (frames.at(-1)?.t ?? 0));
	function seek(h: number) {
		follow = false;
		if (exact) hour = Math.min(h, replayT);
		else {
			let i = 0;
			while (i < frames.length - 1 && frames[i + 1].t <= h) i++;
			idx = i;
		}
	}

	// --- relations the LLM set, from the decisions
	const relUpdates = $derived(
		turns.filter((t) => Array.isArray(t.relations) && t.relations.length).map((t) => ({ seat: t.seat, t: t.t, relations: t.relations }) as RelUpdate)
	);
	const pactColor: Record<string, string> = { active: 'text-good', broken: 'text-bad', ended: 'text-muted', proposed: 'text-warn' };

	// Each seat's free specialists at the current moment, by kind (from the frame).
	const rosters = $derived.by(() => {
		const out = new Map<number, Map<string, number>>();
		for (const list of Object.values(frame?.specs ?? {}))
			for (const [kind, owner, captive] of list) {
				if (captive || kind === 'commodore') continue;
				const m = out.get(owner) ?? new Map<string, number>();
				m.set(kind, (m.get(kind) ?? 0) + 1);
				out.set(owner, m);
			}
		return out;
	});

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
		} else if (e.key === 'ArrowRight') {
			if (exact) hour = Math.min(replayT, hour + (e.shiftKey ? 24 : 1));
			else idx = Math.min(frames.length - 1, idx + (e.shiftKey ? 24 : 1));
		} else if (e.key === 'ArrowLeft') {
			if (exact) hour = Math.max(0, hour - (e.shiftKey ? 24 : 1));
			else idx = Math.max(0, idx - (e.shiftKey ? 24 : 1));
		}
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
			{#if loading || (exact && !frame)}
				<div class="grid aspect-square place-items-center text-sm text-muted">Loading replay…</div>
			{:else}
				<MapView {map} {frame} {names} {viewer} follow={followSeat} {layers} events={mapEvents} messages={mapMessages} {pactPairs} {fxHours} {sonarRadius} />
			{/if}
			<div class="mt-3 flex flex-wrap items-center gap-3">
				<button class="btn w-20 justify-center" onclick={() => (playing = !playing)} disabled={exact ? replayT <= 0 : frames.length < 2}>
					{playing ? '❚❚ Pause' : '▶ Play'}
				</button>
				{#if exact}
					<input
						type="range"
						class="min-w-40 flex-1 accent-accent"
						min="0"
						max={Math.max(0, replayT)}
						step={tickH}
						bind:value={hour}
						oninput={() => (follow = hour >= replayT - 1e-6)}
						aria-label="Game time"
					/>
				{:else}
					<input
						type="range"
						class="min-w-40 flex-1 accent-accent"
						min="0"
						max={Math.max(0, frames.length - 1)}
						bind:value={idx}
						oninput={() => (follow = idx >= frames.length - 1)}
						aria-label="Game time"
					/>
				{/if}
				<span class="w-24 text-right font-mono text-sm">{clock(frame?.t ?? 0)}</span>
				<select class="input w-auto" bind:value={speed} aria-label="Playback speed">
					<option value={2}>2 h/s</option><option value={4}>4 h/s</option><option value={12}>12 h/s</option><option value={48}>48 h/s</option>
				</select>
				{#if status === 'running'}
					<label class="flex items-center gap-1.5 text-sm text-muted"><input type="checkbox" bind:checked={follow} class="accent-accent" /> Follow live</label>
				{/if}
			</div>
			<div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
				<label class="flex items-center gap-1.5 text-muted"><Icon path="ui/eye" size={16} />See as
					<select class="input w-auto py-1" bind:value={viewer} aria-label="See the map as one player">
						<option value={-1}>everyone (no fog)</option>
						{#each names as n, i}<option value={i}>{n}</option>{/each}
					</select>
				</label>
				<label class="flex items-center gap-1.5 text-muted"><Icon path="ui/follow" size={16} />Follow
					<select class="input w-auto py-1" bind:value={followSeat} aria-label="Keep one player's capital centred">
						<option value={-1}>nobody</option>
						{#each names as n, i}<option value={i}>{n}</option>{/each}
					</select>
				</label>
				<label class="flex items-center gap-1.5 text-muted"><input type="checkbox" class="accent-accent" bind:checked={layers.territory} /><Icon path="ui/territory" size={16} />Territory</label>
				<label class="flex items-center gap-1.5 text-muted"><input type="checkbox" class="accent-accent" bind:checked={layers.diplomacy} /><Icon path="ui/chat" size={16} />Pacts &amp; chat</label>
				<label class="flex items-center gap-1.5 text-muted"><input type="checkbox" class="accent-accent" bind:checked={layers.effects} /><Icon path="ui/effects" size={16} />Effects</label>
			</div>
			{#if oreSeries.hours.length > 1}
				<div class="mt-3"><Timeline hours={oreSeries.hours} ore={oreSeries.ore} {names} {markers} now={frame?.t ?? 0} maxH={timelineMax} {victory} onseek={seek} /></div>
			{/if}
			<p class="mt-2 text-xs text-faint">
				{#if exact}
					Exact replay{replayEnd ? '' : ` · computing h${Math.floor(replayT)}…`} · Space plays/pauses · ←/→ step an hour (Shift: a day) · hover ports and ships for details
				{:else}
					Space plays/pauses · ←/→ step one frame (Shift: a day) · hover ports and ships for details
				{/if}
			</p>
			{#if replayFailed}<p class="mt-1 text-xs text-warn">{replayFailed}</p>{/if}
		</div>

		<div class="card mt-4 overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="border-b border-line"><tr><th class="th">Seat</th><th class="th">Kind</th><th class="th w-1/3">Ore</th><th class="th text-right">Ports</th><th class="th text-right">Ore/day</th><th class="th">Specialists</th></tr></thead>
				<tbody>
					{#each standings as s}
						<tr class="border-b border-line/60 last:border-0 {s.cur && !s.cur[3] ? 'opacity-50' : ''}">
							<td class="td"><SeatChip seat={s.seat} name={s.agent} winner={s.seat === (live?.winner ?? g.winner) && atLatest && status !== 'running'} href="/agents/{encodeURIComponent(s.agent)}" /></td>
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
							<td class="td">
								<div class="flex flex-wrap items-center gap-1">
									{#each [...(rosters.get(s.seat) ?? new Map())] as [kind, n] (kind)}
										<span class="inline-flex items-center rounded bg-raised px-0.5" title="{specName(kind)}{n > 1 ? ` ×${n}` : ''}">
											<Icon path="specialists/{kind}" size={16} color={seatColor(s.seat)} title={specName(kind)} />
											{#if n > 1}<span class="pr-0.5 text-[10px] text-muted">{n}</span>{/if}
										</span>
									{/each}
								</div>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>

	<aside class="card flex max-h-[calc(100vh-7rem)] min-h-96 flex-col lg:sticky lg:top-20">
		<div class="flex border-b border-line text-sm" role="tablist">
			{#each [['chat', `Chat ${shownMsgs.length}`], ['pacts', `Pacts ${shownPacts.length}`], ['events', 'Events'], ['decisions', `Decisions ${shownTurns.length}`], ['relations', 'Relations']] as [k, label]}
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
						<li class="flex items-center gap-2">
							<span class="shrink-0 font-mono text-xs text-faint">{clock(e.t)}</span>
							{#if eventIcon(e)}<Icon path={eventIcon(e)!} size={16} color={eventSeat(e) >= 0 ? seatColor(eventSeat(e)) : '#93a4b5'} />{/if}
							<span>{@html eventText(e, name)}</span>
						</li>
					{:else}
						<li class="text-muted">Nothing yet.</li>
					{/each}
				</ol>
			{:else if tab === 'relations'}
				<RelationsGrid updates={relUpdates} {names} {now} />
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
