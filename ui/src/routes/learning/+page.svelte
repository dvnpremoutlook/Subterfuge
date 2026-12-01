<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import LineChart from '$lib/components/LineChart.svelte';
	import StatusBadge from '$lib/components/StatusBadge.svelte';
	import { ago, compact, duration } from '$lib/format';
	import { behaviourLine, personaOf, SEAT_COLORS, type Behaviour } from '$lib/seats';

	let { data } = $props();
	type Eval = { win_vs_start?: number; score_vs_start?: number; win_vs_past?: number; score_vs_past?: number; betrayals_per_game?: number; pacts_per_game?: number; eval_games?: number } & Record<string, number | undefined>;
	// a check as the charts read it (same shape as before: metrics.eval)
	type Check = { games: number; metrics: { eval: Eval } };
	const checks = $derived((data.checks as unknown as { games: number; data: Eval }[]).filter((c) => c.data?.win_vs_start !== undefined).map((c) => ({ games: c.games, metrics: { eval: c.data } }) as Check));
	const run = $derived(data.run);
	const running = $derived(run?.status === 'running');

	$effect(() => {
		if (!running) return;
		const id = setInterval(() => invalidateAll(), 5000);
		return () => clearInterval(id);
	});

	// --- the verdict: average the last few checks to steady the numbers
	const LAST = 3;
	function recent(key: string) {
		const vals = checks.slice(-LAST).map((r) => r.metrics.eval?.[key]).filter((v): v is number => typeof v === 'number');
		return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : undefined;
	}
	// games behind a measure's average over the last checks that have it
	const gamesFor = (key: string) =>
		checks
			.filter((r) => typeof r.metrics.eval?.[key] === 'number')
			.slice(-LAST)
			.reduce((a, r) => a + (r.metrics.eval?.eval_games ?? 24), 0);
	// 95% margin of a share from n games: about 1/sqrt(n)
	const marginOf = (n: number) => (n > 0 ? 1 / Math.sqrt(n) : 1);
	const vsStart = $derived(recent('win_vs_start'));
	const vsPast = $derived(recent('win_vs_past'));
	// against the networks as this run started (runs before this check have none)
	const vsRun = $derived(recent('win_vs_run_start'));
	const nRun = $derived(gamesFor('win_vs_run_start'));
	const marginRun = $derived(marginOf(nRun));
	const nStart = $derived(gamesFor('win_vs_start'));
	const nPast = $derived(gamesFor('win_vs_past'));
	const margin = $derived(marginOf(nStart));
	const marginPast = $derived(marginOf(nPast));
	type Verdict = { word: string; tone: string; detail: string };
	const verdict = $derived.by((): Verdict | null => {
		if (vsStart === undefined) return null;
		const better = vsStart > 0.5 + margin,
			worse = vsStart < 0.5 - margin;
		// progress within the run: against its start when measured, else recent versions
		const [prog, mProg] = vsRun !== undefined ? [vsRun, marginRun] : [vsPast, marginPast];
		const climbing = prog !== undefined && prog > 0.5 + mProg,
			slipping = prog !== undefined && prog < 0.5 - mProg;
		if (better && climbing) return { word: 'Improving', tone: 'text-good border-good/50', detail: 'Better than the untrained networks, and better than at the start of this run.' };
		if (better) return { word: 'Better, levelling off', tone: 'text-good border-good/50', detail: 'Clearly better than where they started; the last few hundred games added little. More games or a tweak to training may be needed.' };
		if (slipping || worse) return { word: 'Slipping', tone: 'text-warn border-warn/50', detail: 'They currently do worse than earlier in this run or than the untrained networks. Early on this is often noise or exploration; if it lasts, training needs a look.' };
		if (climbing) return { word: 'Starting to improve', tone: 'text-good border-good/50', detail: 'Better than earlier in this run, not yet clearly ahead of the untrained networks.' };
		return { word: 'No clear change yet', tone: 'text-muted border-line', detail: 'Within the noise so far. Give it more games.' };
	});
	// benchmarks: paired games between two lineups, with 95% intervals
	type Bench = { id: number; job_id: number | null; created_at: string; a: string; b: string; games: number;
		data: { wins_a: number; wins_b: number; share: number; share_lo: number; share_hi: number; diff: number; diff_lo: number; diff_hi: number; ore_a: number; ore_b: number; hours: number } };
	const benches = $derived((data.benches ?? []) as unknown as Bench[]);
	const benchTone = (b: Bench) => (b.data.share_lo > 0.5 ? 'text-good' : b.data.share_hi < 0.5 ? 'text-warn' : 'text-muted');
	const benchWord = (b: Bench) => (b.data.share_lo > 0.5 ? 'stronger' : b.data.share_hi < 0.5 ? 'weaker' : 'no clear difference');
	// the guard stopped this run and put the agents back on their best networks
	const guarded = $derived(checks.find((c) => c.metrics.eval?.guard_restored !== undefined));
	const pct = (v: number | undefined) => (v === undefined ? '–' : `${Math.round(v * 100)}%`);

	// --- progress of the selected run
	const perHour = $derived.by(() => {
		if (!run?.started_at || !run.games_done) return 0;
		const h = (new Date(run.finished_at ?? Date.now()).getTime() - new Date(run.started_at).getTime()) / 3.6e6;
		return h > 0 ? run.games_done / h : 0;
	});
	const eta = $derived(running && perHour > 0 ? ((run!.games - run!.games_done) / perHour) * 3.6e6 : 0);
	const fmtDur = (ms: number) => (ms > 3.6e6 ? `${(ms / 3.6e6).toFixed(1)} h` : `${Math.max(1, Math.round(ms / 6e4))} min`);
	// checks run every eval_every updates when set, else every eval_every_games (default 800) games
	const checkEvery = $derived(
		run?.eval_every_set ? (run?.batch ?? 32) * run.eval_every_set : Math.max(1, Math.round((run?.eval_every_games ?? 800) / (run?.batch ?? 32))) * (run?.batch ?? 32)
	);

	// --- charts: one question each
	const xs = $derived(checks.map((r) => r.games));
	const series = (key: string, name: string, color: string) => [{ name, color, values: checks.map((r) => r.metrics.eval?.[key] ?? null) }];

	// --- moving away from the hints: first update vs the latest few
	const HEADS: [string, string, string][] = [
		['diplomacy', 'answer', 'Answering pact offers'],
		['diplomacy', 'propose', 'Proposing pacts'],
		['diplomacy', 'partner', 'Keeping, leaving or betraying partners'],
		['diplomacy', 'stance', 'How they regard each player'],
		['tactics', 'attack', 'Where to send subs'],
		['tactics', 'rig', 'Building rigs'],
		['tactics', 'hire', 'Hiring specialists'],
		['tactics', 'escort', 'Taking specialists along']
	];
	type Drift = { base: string; head: string; start: number | null; now: number | null };
	function hint(model: string, head: string) {
		const d = (data.drift as unknown as Drift[]).find((x) => x.base === model && x.head === head);
		return d && d.start !== null && d.now !== null ? { start: d.start, now: d.now } : null;
	}

	// each agent's own networks, and its win rate (playing its current
	// networks) over the last few checks
	type AgentRow = { agent: string; base: string; version: number; games: number; heuristic: Record<string, number> | null };
	const agentRows = $derived.by(() => {
		const rows = data.agents as unknown as AgentRow[];
		const names = [...new Set(rows.map((r) => r.agent))].sort((a, b) => Number(a.split('-')[1]) - Number(b.split('-')[1]));
		const avg = (h: Record<string, number> | null | undefined) => {
			const v = Object.values(h ?? {});
			return v.length ? v.reduce((a, b) => a + b, 0) / v.length : undefined;
		};
		return names.map((a) => {
			const t = rows.find((r) => r.agent === a && r.base === 'tactics');
			const d = rows.find((r) => r.agent === a && r.base === 'diplomacy');
			return { agent: a, version: Math.max(t?.version ?? 0, d?.version ?? 0), games: t?.games ?? d?.games ?? 0,
				wins: recent('agent_win/' + a), hintTac: avg(t?.heuristic), hintDip: avg(d?.heuristic),
				specSent: latest?.['spec_launch/' + a], specLost: latest?.['spec_lost/' + a],
				was: personaOf(behaviourAt(firstFormed(a), a)), now: personaOf(behaviourAt(checks.at(-1), a)), why: behaviourAt(checks.at(-1), a) };
		});
	});
	// an agent's record as a check saw it (runs before behaviour was recorded have none)
	function behaviourAt(c: Check | undefined, a: string): Behaviour | null {
		const e = c?.metrics.eval;
		if (!e || e['games/' + a] === undefined) return null;
		return { games: e['games/' + a]!, betray: e['betray/' + a] ?? 0.5, reliable: e['reliable/' + a] ?? 0.5, accept: e['accept/' + a] ?? 0.5 };
	}
	// the first check at which the agent had a persona
	const firstFormed = (a: string) => checks.find((c) => personaOf(behaviourAt(c, a)) !== 'forming');

	// --- how they play
	const first = $derived(checks[0]?.metrics.eval);
	const latest = $derived(checks.at(-1)?.metrics.eval);
	// --- specialists: the first check that measured them, and the latest
	const firstSpec = $derived(checks.find((c) => c.metrics.eval?.spec_launch !== undefined)?.metrics.eval);
	const hireShares = $derived(
		Object.entries(latest ?? {})
			.filter(([k, v]) => k.startsWith('hire/') && typeof v === 'number')
			.map(([k, v]) => ({ kind: k.slice(5).replace('_', ' '), share: v as number }))
			.sort((a, b) => b.share - a.share)
	);
	const num = (v: number | undefined, d = 1) => (v === undefined ? '–' : v.toFixed(d));
	type Run = { id: number; games: number; status: string; created_at: string };
	const runs = $derived(data.runs as unknown as Run[]);
	const runLabel = (r: Run) => `#${r.id} · ${compact(r.games)} games · ${r.status} · ${ago(r.created_at)}`;
</script>

<svelte:head><title>Learning · Tidebound</title></svelte:head>

<div class="mb-4 flex flex-wrap items-end gap-x-6 gap-y-3">
	<div class="min-w-0 flex-1">
		<h1 class="text-xl font-semibold">Learning</h1>
		<p class="mt-1 max-w-3xl text-sm text-muted">
			Is training making the agents better? Each training run is measured against itself: the networks play their best moves against
			the untrained networks, against the networks as this run started, and against their own recent versions.
		</p>
	</div>
	{#if data.runs.length}
		<label class="text-sm"><span class="label">Training run</span>
			<select class="input w-auto" value={run?.id} onchange={(e) => goto(`?run=${(e.target as HTMLSelectElement).value}`, { keepFocus: true })}>
				{#each runs as r}<option value={r.id}>{runLabel(r)}</option>{/each}
			</select>
		</label>
	{/if}
</div>

{#if !run}
	<div class="card p-6 text-sm text-muted">No training runs yet. Start one on the <a class="text-accent hover:underline" href="/runs">Runs</a> page.</div>
{:else}
	{#if guarded}
		<div class="mb-4 rounded-lg border border-warn/50 bg-warn/10 p-4 text-sm">
			<b class="text-warn">Training stopped itself.</b> After {compact(guarded.games)} games the agents were winning clearly less than at
			the start of this run, so every agent went back to its best checked networks (update {guarded.metrics.eval?.guard_restored} of this
			run) and those were saved as the latest. Check the charts below for when it went wrong before starting another run.
		</div>
	{/if}
	<!-- verdict + progress -->
	<div class="mb-6 grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
		<section class="card p-5">
			{#if verdict}
				<div class="flex flex-wrap items-center gap-3">
					<span class="rounded-full border px-3 py-1 text-sm font-semibold {verdict.tone}">{verdict.word}</span>
					<span class="text-sm text-muted">{verdict.detail}</span>
				</div>
				<div class="mt-4 grid gap-4 sm:grid-cols-3">
					<div>
						<div class="text-3xl font-semibold">{pct(vsStart)}</div>
						<div class="text-sm">of games won against the <b>untrained</b> networks</div>
						<div class="text-xs text-muted">50% would mean no better than where they started</div>
					</div>
					<div>
						<div class="text-3xl font-semibold">{pct(vsRun)}</div>
						<div class="text-sm">won against <b>this run's start</b></div>
						<div class="text-xs text-muted">{vsRun === undefined ? 'not measured in this run' : 'above 50% means this run made them better'}</div>
					</div>
					<div>
						<div class="text-3xl font-semibold">{pct(vsPast)}</div>
						<div class="text-sm">won against <b>recent versions</b></div>
						<div class="text-xs text-muted">{vsPast === undefined ? `starts once an earlier version is saved (after ${compact((run.batch ?? 16) * 10)} games)` : 'versions 10–80 updates old, so slow progress shows here last'}</div>
					</div>
				</div>
				<p class="mt-3 text-xs text-faint">
					Averages over the last few checks: {nStart} games against the untrained networks (give or take about {Math.round(margin * 100)} points){#if vsRun !== undefined}, {nRun} against this run's start (about {Math.round(marginRun * 100)} points){/if}{#if vsPast !== undefined}, {nPast} against recent versions (about {Math.round(marginPast * 100)} points){/if}.
					More games narrow this.
				</p>
			{:else}
				<div class="text-lg font-semibold">Too early to tell</div>
				<p class="mt-1 text-sm text-muted">
					The first check comes after {compact(checkEvery)} training games{run.games_done < checkEvery ? ` (${compact(checkEvery - run.games_done)} to go)` : ''}.
				</p>
			{/if}
		</section>
		<section class="card p-5">
			<div class="flex items-center gap-2"><h2 class="font-semibold">Run #{run.id}</h2><StatusBadge status={run.status} /></div>
			<div class="mt-3 h-2 overflow-hidden rounded-full bg-raised"><div class="h-full rounded-full bg-accent" style="width:{(100 * run.games_done) / run.games}%"></div></div>
			<div class="mt-2 text-sm">{compact(run.games_done)} of {compact(run.games)} games</div>
			<dl class="mt-2 space-y-0.5 text-xs text-muted">
				{#if perHour}<div>{compact(perHour)} games an hour</div>{/if}
				{#if eta}<div>about {fmtDur(eta)} to go</div>{/if}
				{#if run.started_at}<div>ran {duration(run.started_at, run.finished_at)}</div>{/if}
				<div>checked every {compact(checkEvery)} games</div>
			</dl>
		</section>
	</div>

	{#if checks.length > 1}
		<div class="grid gap-6 lg:grid-cols-2">
			<section class="card min-w-0 p-4">
				<h2 class="font-semibold">Better than where they started?</h2>
				<p class="mb-3 text-xs text-muted">Share of games won against the untrained networks, at each check. Each check is {checks.at(-1)?.metrics.eval?.eval_games ?? 24} games, so single points jump around; watch the trend.</p>
				<LineChart {xs} series={series('win_vs_start', 'wins', SEAT_COLORS[0])} xLabel="games" fmt={(v) => `${Math.round(v * 100)}%`} ref={{ value: 0.5, label: 'no better' }} legend={false} />
			</section>
			<section class="card min-w-0 p-4">
				<h2 class="font-semibold">Still improving?</h2>
				<p class="mb-3 text-xs text-muted">Share of games won against the agents' own networks as this run started, and against a mix of recent versions (up to 8, saved every 10 updates). Above the line, the latest versions are stronger.</p>
				<LineChart {xs} series={[...series('win_vs_run_start', "vs this run's start", SEAT_COLORS[1]), ...series('win_vs_past', 'vs recent versions', SEAT_COLORS[2])]} xLabel="games" fmt={(v) => `${Math.round(v * 100)}%`} ref={{ value: 0.5, label: 'same strength' }} legend={checks.some((c) => c.metrics.eval?.win_vs_run_start !== undefined)} />
			</section>
		</div>
	{/if}

	<div class="mt-6 grid gap-6 lg:grid-cols-2">
		<section class="card p-4">
			<h2 class="font-semibold">How they play</h2>
			<p class="mb-3 text-xs text-muted">In the check games, first check → latest.</p>
			{#if latest}
				<div class="grid grid-cols-2 gap-4">
					<div>
						<div class="text-2xl font-semibold">{latest.pacts_per_game?.toFixed(0) ?? '–'}</div>
						<div class="text-sm">pacts signed per game</div>
						<div class="text-xs text-muted">was {first?.pacts_per_game?.toFixed(0) ?? '–'}</div>
					</div>
					<div>
						<div class="text-2xl font-semibold">{latest.betrayals_per_game?.toFixed(1) ?? '–'}</div>
						<div class="text-sm">betrayals per game</div>
						<div class="text-xs text-muted">was {first?.betrayals_per_game?.toFixed(1) ?? '–'}</div>
					</div>
				</div>
			{:else}
				<p class="text-sm text-muted">After the first check.</p>
			{/if}
		</section>
		<section class="card p-4">
			<h2 class="font-semibold">Finding their own play</h2>
			<p class="mb-3 text-xs text-muted">
				Both networks started out copying hints (for diplomacy, the persona the agent's own recent play matches, the old hand-written tactics for the fleet). Share of
				choices that still match the hint: at the start → now. Lower means more of their own play.
			</p>
			<ul class="space-y-2">
				{#each HEADS as [model, head, label]}
					{@const h = hint(model, head)}
					{#if h}
						<li>
							<div class="flex justify-between text-sm"><span>{label}</span><span class="text-muted">{pct(h.start)} → <b class="text-ink">{pct(h.now)}</b></span></div>
							<div class="relative mt-1 h-1.5 rounded-full bg-raised">
								<div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width:{h.now * 100}%"></div>
								<div class="absolute -top-0.5 h-2.5 w-0.5 bg-muted" style="left:{h.start * 100}%" title="at the start"></div>
							</div>
						</li>
					{/if}
				{/each}
			</ul>
		</section>
	</div>

	<section class="card mt-6 min-w-0 p-4">
		<h2 class="font-semibold">Benchmarks</h2>
		<p class="mb-3 text-xs text-muted">
			Larger, fairer comparisons than the checks: pairs of games on the same map with the two sides swapping seats, best moves only, no
			reputations. Run at the end of every training run (against its start) and by hand with <code>tideworker -bench latest:1500</code>.
			The bar is the first side's share of the games won, with its 95% range; the line in the middle is even.
		</p>
		{#if benches.length}
			<ul class="space-y-3">
				{#each benches as b}
					<li>
						<div class="flex flex-wrap items-baseline justify-between gap-x-4 text-sm">
							<span><b>{b.a}</b> vs {b.b} <span class="text-xs text-muted">· {b.games} games{b.job_id ? '' : ' · by hand'} · {ago(b.created_at)}</span></span>
							<span class={benchTone(b)}>won {b.data.wins_a}–{b.data.wins_b} ({pct(b.data.share)}, {pct(b.data.share_lo)}–{pct(b.data.share_hi)}) · {benchWord(b)}</span>
						</div>
						<div class="relative mt-1 h-2 rounded-full bg-raised">
							<div class="absolute inset-y-0 rounded-full bg-accent/40" style="left:{b.data.share_lo * 100}%; width:{(b.data.share_hi - b.data.share_lo) * 100}%"></div>
							<div class="absolute -top-0.5 h-3 w-1 rounded bg-accent" style="left:calc({b.data.share * 100}% - 2px)"></div>
							<div class="absolute -top-1 h-4 w-px bg-muted" style="left:50%"></div>
						</div>
						<div class="mt-0.5 text-xs text-muted">
							place reward {b.data.diff >= 0 ? '+' : ''}{b.data.diff.toFixed(2)} ({b.data.diff_lo.toFixed(2)} to {b.data.diff_hi.toFixed(2)}) · ore {b.data.ore_a.toFixed(0)} vs {b.data.ore_b.toFixed(0)} · games of {b.data.hours.toFixed(0)} h
						</div>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="text-sm text-muted">None yet: one runs when a training run finishes.</p>
		{/if}
	</section>

	<section class="card mt-6 min-w-0 p-4">
		<h2 class="font-semibold">Specialists</h2>
		<p class="mb-3 text-xs text-muted">
			In the check games, what the current networks do with specialists: how many they send out per game (on attacks, to defend, or to a port
			where an economy specialist works), how often an attack carries one, and how many end the game captured. These are only for
			watching; the reward is still the finishing place alone.
		</p>
		{#if latest?.spec_launch !== undefined}
			<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
				<div class="grid grid-cols-2 gap-4">
					<div>
						<div class="text-2xl font-semibold">{num(latest.spec_launch)}</div>
						<div class="text-sm">specialists sent out per game</div>
						<div class="text-xs text-muted">was {num(firstSpec?.spec_launch)}</div>
					</div>
					<div>
						<div class="text-2xl font-semibold">{pct(latest.spec_attacks)}</div>
						<div class="text-sm">of attacks carry one</div>
						{#if latest.spec_packages !== undefined}<div class="text-xs text-muted">{pct(latest.spec_packages)} planned around them</div>{/if}
						<div class="text-xs text-muted">was {pct(firstSpec?.spec_attacks)}</div>
					</div>
					<div>
						<div class="text-2xl font-semibold">{num(latest.spec_place ?? latest.spec_reloc)}</div>
						<div class="text-sm">moved between their ports, per game</div>
						<div class="text-xs text-muted">to where they work or attacks leave from · was {num(firstSpec?.spec_place ?? firstSpec?.spec_reloc)}</div>
					</div>
					<div>
						<div class="text-2xl font-semibold">{num(latest.spec_lost)}</div>
						<div class="text-sm">captured per game</div>
						<div class="text-xs text-muted">was {num(firstSpec?.spec_lost)}</div>
					</div>
				</div>
				<div class="min-w-0">
					<div class="mb-2 text-sm">What they hire <span class="text-xs text-muted">(share of hires, latest check)</span></div>
					<ul class="space-y-1">
						{#each hireShares.slice(0, 10) as h}
							<li class="flex items-center gap-2 text-xs">
								<span class="w-28 shrink-0 capitalize">{h.kind}</span>
								<div class="h-1.5 flex-1 rounded-full bg-raised"><div class="h-full rounded-full bg-accent" style="width:{Math.min(100, h.share * 100 * 3)}%"></div></div>
								<span class="w-9 text-right text-muted">{pct(h.share)}</span>
							</li>
						{/each}
					</ul>
				</div>
			</div>
		{:else}
			<p class="text-sm text-muted">Measured from the first check of runs after specialists could travel.</p>
		{/if}
	</section>

	<section class="card mt-6 min-w-0 p-4">
		<h2 class="font-semibold">Each agent</h2>
		<p class="mb-3 text-xs text-muted">
			Every agent has its own two networks and learns only from its own seat, so they can grow apart. Wins: share of check games an agent
			won while playing its current networks (half the seats are opponents, so 10% is a fair share). Hint match: how much of its play still
			follows its starting hints (lower = more its own). Persona: nobody is given one; it is read from how the agent has played in the
			run's recent games (hover for the numbers), and it picks whose choices the agent's diplomacy hint shows.
		</p>
		{#if agentRows.length}
			<div class="overflow-x-auto">
				<table class="w-full text-sm">
					<thead class="border-b border-line"><tr><th class="th">Agent</th><th class="th">Persona (first → now)</th><th class="th text-right">Updates</th><th class="th text-right">Wins in checks</th><th class="th text-right">Diplomacy hint match</th><th class="th text-right">Tactics hint match</th><th class="th text-right">Specialists sent / lost per game</th></tr></thead>
					<tbody>
						{#each agentRows as a}
							<tr class="border-b border-line/60 last:border-0">
								<td class="td"><a class="text-accent hover:underline" href="/agents/{a.agent}">{a.agent}</a></td>
								<td class="td text-muted" title={a.why ? behaviourLine(a.why) : 'not recorded in this run'}>
									{#if a.why}{#if a.was !== a.now && a.was !== 'forming'}{a.was} → {/if}<span class="text-ink">{a.now}</span>{:else}–{/if}
								</td>
								<td class="td text-right text-muted">{a.version}</td>
								<td class="td text-right">{pct(a.wins)}</td>
								<td class="td text-right">{pct(a.hintDip)}</td>
								<td class="td text-right">{pct(a.hintTac)}</td>
								<td class="td text-right">{num(a.specSent)} / {num(a.specLost)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{:else}
			<p class="text-sm text-muted">This run trained the older shared networks (before each agent had its own).</p>
		{/if}
	</section>
{/if}
