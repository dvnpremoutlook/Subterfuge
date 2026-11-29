<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { ago, clock, pct } from '$lib/format';

	let { data } = $props();
	$effect(() => {
		const id = setInterval(() => invalidateAll(), 10000);
		return () => clearInterval(id);
	});
	const n = (x: number | null, d = 3) => (x == null ? '–' : x.toFixed(d));
</script>

<svelte:head><title>RL · Tidebound</title></svelte:head>

<h1 class="mb-1 text-xl font-semibold">Live RL</h1>
<p class="mb-4 max-w-3xl text-sm text-muted">
	At every decision a learner samples a group of candidate decisions; each is scored by playing copies of the game to the end
	with scripted stand-ins. GRPO then trains a LoRA adapter toward the candidates that beat their group. Rewards are final
	scores: 1 for a win, otherwise up to 0.5 for ore and survival.
</p>

{#if data.collected.length === 0}
	<div class="card p-6 text-sm text-muted">
		No RL data yet. Start a worker, then run <code class="font-mono text-xs">scripts/rl_loop.sh</code>, or queue a run with
		Live RL ticked on the Runs page.
	</div>
{:else}
	<h2 class="mb-2 text-sm font-semibold text-muted uppercase">Collected per version</h2>
	<div class="card overflow-x-auto">
		<table class="w-full text-sm">
			<thead class="border-b border-line">
				<tr>
					<th class="th">Version</th><th class="th text-right">Groups</th>
					<th class="th text-right" title="Groups whose candidates scored differently: these carry a learning signal">With signal</th>
					<th class="th text-right">Mean reward</th>
					<th class="th text-right" title="How much better the best candidate scored than its group's average">Best-of-group gain</th>
					<th class="th text-right" title="Candidates the game could not use (unparseable)">Unusable</th>
					<th class="th text-right">Trained</th>
				</tr>
			</thead>
			<tbody>
				{#each data.collected as c}
					<tr class="border-b border-line/60 last:border-0">
						<td class="td font-medium">{c.version || '–'}</td>
						<td class="td text-right">{c.groups}</td>
						<td class="td text-right text-muted">{pct(c.usable / c.groups)}</td>
						<td class="td text-right">{n(c.mean_reward)}</td>
						<td class="td text-right text-muted">+{n(c.best_gain)}</td>
						<td class="td text-right {c.invalid > 0.1 ? 'text-warn' : 'text-muted'}">{pct(c.invalid)}</td>
						<td class="td text-right text-muted">{c.trained}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>

	<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">How each version plays</h2>
	<div class="card overflow-x-auto">
		<table class="w-full text-sm">
			<thead class="border-b border-line">
				<tr><th class="th">Seat</th><th class="th text-right">Games</th><th class="th text-right">Win rate</th><th class="th text-right">Chance</th><th class="th text-right">Avg place</th><th class="th text-right">Avg ore</th></tr>
			</thead>
			<tbody>
				{#each data.seats as s}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="font-medium hover:text-accent" href="/agents/{encodeURIComponent(s.agent)}">{s.agent}</a></td>
						<td class="td text-right text-muted">{s.games}</td>
						<td class="td text-right font-medium">{pct(s.win_rate, 1)}</td>
						<td class="td text-right text-muted">{pct(1 / s.players)}</td>
						<td class="td text-right">{n(s.place, 2)} <span class="text-faint">/ {Math.round(s.players)}</span></td>
						<td class="td text-right text-muted">{Math.round(s.ore ?? 0)}</td>
					</tr>
				{:else}
					<tr><td class="td text-muted" colspan="6">No finished games with versioned seats yet.</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="mt-1 text-xs text-faint">From v1 on, an @base seat plays the untrained model in the same games, so compare a version with @base, not with older rounds.</p>
{/if}

<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">Adapters</h2>
<div class="card overflow-x-auto">
	<table class="w-full text-sm">
		<thead class="border-b border-line">
			<tr><th class="th">Version</th><th class="th text-right">Groups used</th><th class="th text-right">Steps</th><th class="th text-right">Mean loss</th><th class="th text-right">Reward then</th><th class="th">Trained</th></tr>
		</thead>
		<tbody>
			{#each data.adapters as a}
				<tr class="border-b border-line/60 last:border-0">
					<td class="td font-medium">v{a.version}</td>
					<td class="td text-right">{a.groups_used}</td>
					<td class="td text-right text-muted">{a.steps}</td>
					<td class="td text-right text-muted">{n(a.metrics.mean_loss, 4)}</td>
					<td class="td text-right text-muted">{n(a.metrics.mean_reward)}</td>
					<td class="td text-xs text-faint">{ago(a.created_at)}</td>
				</tr>
			{:else}
				<tr><td class="td text-muted" colspan="6">No adapters trained yet: v0 is the base model.</td></tr>
			{/each}
		</tbody>
	</table>
</div>

{#if data.recent.length}
	<h2 class="mt-6 mb-2 text-sm font-semibold text-muted uppercase">Recent decision groups</h2>
	<div class="card overflow-x-auto">
		<table class="w-full text-sm">
			<thead class="border-b border-line">
				<tr><th class="th">Group</th><th class="th">Seat</th><th class="th">Game</th><th class="th text-right">Candidates</th><th class="th text-right">Mean</th><th class="th text-right">Spread</th><th class="th text-right">Played</th></tr>
			</thead>
			<tbody>
				{#each data.recent as g}
					<tr class="border-b border-line/60 last:border-0 hover:bg-raised/50">
						<td class="td"><a class="text-accent hover:underline" href="/rl/{g.id}">#{g.id}</a></td>
						<td class="td text-muted">{g.agent}</td>
						<td class="td"><a class="text-muted hover:text-ink" href="/games/{g.game_id}">#{g.game_id} · {clock(g.t)}</a></td>
						<td class="td text-right text-muted">{g.n}</td>
						<td class="td text-right">{n(g.reward_mean)}</td>
						<td class="td text-right text-muted">{n(g.reward_std)}</td>
						<td class="td text-right font-medium">{n(g.chosen_reward)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}
