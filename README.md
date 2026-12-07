# Tidebound

Tidebound is a slow, real-time naval strategy game. Players hold ports,
build up crew, launch ships across a wrapping sea and race to 200 ore. This
repository contains a deterministic Go engine, bots, diplomat and LLM agents,
a batch simulator, a Postgres-backed job queue and a web UI (`ui/`) for
watching and analysing games.

The game is specified in [`spec/`](spec/) and built spec-first: rules are
numbered, every rule has an executable scenario, and the tests fail if a rule
is left untested. See [`spec/README.md`](spec/README.md) for the workflow.

Requirements: Go 1.24 or newer. The database and web UI also need Postgres and
Bun (see *Database and web UI*).

## Quick start

```bash
go test ./...
```

```bash
go run ./cmd/tidesim -games 100 -bots greedy,greedy,greedy-aggro,greedy-miner,random,passive -out results.csv
```

```bash
go run ./cmd/tidesim -games 1 -seed 7 -replay replay.json
```

```bash
go run ./cmd/tidesim -games 50 -set ship_speed=1.5 -set sonar_radius=30
```

A 6-player bot game takes about 0.07 s. `-workers N` sets how many games run
in parallel; the default is all cores. `-replay` writes the first game's
hourly snapshots and events as JSON, for analysis outside the database.

## Layout

| Path | What |
|---|---|
| `spec/rules.md` | The rules, numbered (R-COMBAT-3, R-SPEC-GUNNER, …) |
| `spec/specialists.json` | The 25-specialist roster and all of its numbers |
| `spec/scenarios/` | 47 executable scenarios, one or more per rule |
| `engine/` | The game engine; comments cite rule IDs |
| `conformance/` | Runs the scenarios and checks rule coverage |
| `bots/` | Passive, random and greedy bots (with aggro and miner variants) |
| `cmd/tidesim` | Batch runner: CSV results, JSON replays |
| `policy/` | Tunable tactical policy (genome + intents), MAP-Elites archive, evaluation |
| `diplomat/` | Diplomacy agent: scripted personas and an LLM brain (OpenAI-compatible) |
| `history/` | Game records, opponent reputations, lessons |
| `arena/` | Every seat type by name; plays and records games |
| `cmd/tidetune` | Quality-diversity search for policy genomes → `archive.json` |
| `cmd/tidehist` | Reputation table, lessons, fine-tuning data export |
| `cmd/tidegym` + `python/` | RL environment over JSON lines, numpy REINFORCE re-ranker |
| `pgstore/` | Postgres schema (migrations), game recorder, job queue, reputations view |
| `cmd/tideworker` | Runs queued jobs and streams games into Postgres |
| `ui/` | SvelteKit + Tailwind web UI (Bun) that reads Postgres |
| `frames/` + `cmd/tidewasm` | Frame format the UI draws; the engine compiled to WebAssembly for exact replays |
| `learner/` | The agents' networks (tactics and diplomacy) and their PPO trainer |
| `rl/` + `python/rl/` + `scripts/rl_loop.sh` | Parked: GRPO LoRA training of the LLM itself (see the end of *The ten agents*) |

## The game in brief

- **Ports.** Shipyards make 6 crew every 8 h. Reactors raise your crew cap
  by 50 and have strong shields. Rigs pay ore every day.
- **Ships** carry crew and specialists. A ship leaves 10 minutes after you
  order it, and you can cancel it until then.
- **Combat** runs in four phases: specialists, shield, crew, capture.
- **Ore.** Each rig pays one ore per port you own every 24 h. 200 ore wins.
- **Commodore.** Your leader hires a specialist every 18 h. Lose it and you
  are out.
- **Fog of war.** You see only within sonar range of your ports.

### Specialists

| Role | Specialists |
|---|---|
| Leader | Commodore |
| Combat | Gunner, Boarding Master, Bosun, Breacher, Fireship, Marine, Warden |
| Movement | Windcaller, Cartographer, Courier, Tidewright |
| Economy | Shipwright, Quartermaster, Prospector, Assayer, Recruiter, Ransomer |
| Defense | Mason, Lamplighter, Boom Keeper |
| Intelligence | Lookout, Signalman, Smoke Runner |
| Subversion | Agitator |

Exact effects are in `spec/rules.md` (section *Specialists*) and in the UI.

## Playing in the browser

- **Select a port.** Click one of your ports to select it.
- **Send a ship.** Set the crew, tick any specialists to send, then press
  **Send…** and click a target port. Clicking an enemy ship sends an
  interceptor instead. Esc cancels.
- **Gift.** Tick *Send as a gift* to give crew to another player.
- **Other actions.** **Build rig** and **Shield off/on** act on the selected
  port. **Back** (in the players list) backs a player you lead by 20 or more
  ore.
- **Hiring.** Hire offers appear on the right when your Commodore can hire.
- **Clock.** Space pauses. The speed menu sets game hours per real second,
  and **+1 h** jumps ahead.

## Writing a bot

```go
type MyBot struct{ bots.Base }

func (b *MyBot) Act(obs *engine.Observation, o *engine.Orders) {
	for _, p := range obs.Mine() {
		// p.Crew, p.Shield, p.Specs; obs.Ports, obs.Ships (fogged), obs.Players
		// obs.Dist(a, b), obs.TravelH(a, b), obs.RigCost, obs.Cap
		// o.Launch(src, target, crew, specIDs, gift); o.Intercept(src, shipID, crew, specIDs)
		// o.BuildRig(id); o.Shield(id, on); o.Back(player); o.Cancel(orderID)
	}
}
```

Register it in `bots.Factories` to use it from `tidesim` and the UI.
`Base.HirePrefs` sets which specialists the bot prefers to hire.

## Calibration

The values under "calibration guesses" in `engine/config.go` (ship speed,
sonar, map density, rig costs) are tunable with `-set`. With the defaults,
bot games last about 14 days of game time.

## Database and web UI

The simulation and the UI are separate processes that share one Postgres
database. Workers write games as they play, including live replay frames,
chat, pacts, LLM transcripts and lessons. The UI reads all of that, and its
only writes are queuing and cancelling runs. Agents read their reputations
and lessons from the same database.

```
UI (ui/, Bun) ──queue jobs──► Postgres ◄──claim jobs, stream games── tideworker (Go) ×N
      ▲                          │                                   tidesim -db / tidetune -db
      └──────── read games, frames, profiles, transcripts ───────────┘
```

1. Create a database. Migrations run automatically on first connect:

```bash
createdb tidebound
```

```bash
export TIDE_DB=postgres://tide@127.0.0.1:5432/tidebound
```

2. Serve the model (any OpenAI-compatible server; llama-server shown) and
   start a worker. LLM settings belong to the worker:

```bash
docker run -d --name tide-llm --gpus all -p 127.0.0.1:8081:8080 -v ~/.cache/llama.cpp:/cache -e LLAMA_CACHE=/cache ghcr.io/ggml-org/llama.cpp:server-cuda -hf ggml-org/gpt-oss-20b-GGUF --jinja -ngl 99 -fa on -c 32768 -np 4 --host 0.0.0.0 --port 8080
```

```bash
go run ./cmd/tideworker -parallel 2 -llm-url http://127.0.0.1:8081/v1 -llm-model gpt-oss
```

3. Start the UI. Start runs on its Runs page (just a number of games) and watch them live:

```bash
cd ui && bun install && bun run dev
```

**Exact replays.** Every recorded game also stores its order log (table
`orders`): each order every seat gave, about 70 KB per game. The engine is
deterministic, so the game page re-plays the log in the browser with the real
engine compiled to WebAssembly, in a Web Worker: every 0.1 h tick, smooth ship
movement, instant scrubbing once computed (a full 504 h game takes about 8 s,
faster than the fastest playback speed). The replay must reproduce the
recorded result; if it doesn't (a game recorded by an older engine), and for
games from before order logs, the page falls back to the stored frames, which
new runs now keep only every 6 h. `bun run dev` and `bun run build` build
`ui/static/tidebound.wasm` first (`bun run wasm` on its own), which needs Go.

**The game viewer** draws every 0.1 h tick with: specialist icons on ports
(a gold ring on each Commodore's port), territory shading, event effects
(captures, battles, rigs, hires, income, betrayals), pact lines and chat
bubbles between players' capitals, zoom/pan and "follow" a player, and
**see as** a player: their fog of war and sonar, exactly as the engine gives
it to that agent. Under the map, an ore-race timeline with markers for
captures, pacts, betrayals and eliminations (click to jump); beside it, a
**Relations** tab with each agent's trust, fear and hostility toward the
others as of the current moment.

Icons are briefed in [`docs/ART.md`](docs/ART.md) (specialists, ports,
ships) and [`docs/ART-2.md`](docs/ART-2.md) (events, controls, relations),
written to paste into a Claude chat; check them at real size with
`ui/static/art/preview.html`. Icons not drawn yet simply don't show.

`tidesim -db $TIDE_DB` records ad-hoc batches into the same database.
A game with hourly frames takes about 3 MB of database space. Deleting a
game row cascades to its frames, events and transcripts. The Postgres tests
run when `TIDE_TEST_DB` points at a server where the user may create
databases:

```bash
TIDE_TEST_DB=postgres://tide@127.0.0.1:5432/postgres go test ./pgstore
```

## The ten agents

Every game seats the same ten agents, `agent-1` to `agent-10`, with lasting
names and reputations. Each agent has its own two trained networks (20 in
all, models `tactics/agent-N` and `diplomacy/agent-N`), learning only from
its own seat, so the agents can grow apart; plus an optional LLM voice:

```
 diplomacy network (learns)                      tactics network (learns)
 ──────────────────────────                      ────────────────────────
 each diplomacy turn:                             at every check-in:
 • accept / reject / let offers wait              • where to send subs, or hold
 • propose a pact (to whom, 48 h or 168 h)  ───►  • which specialist to hire
 • keep, leave or betray each partner   relations • when and where to build a rig
 • regard each player as friendly, neutral,
   wary, hostile or a target

 optional LLM voice: writes the chat that goes with each decision
```

- **Diplomacy network** (`diplomat/netbrain.go`): four decision heads score
  every option from what the agent can see (strength, distance, threats,
  pacts, offers, reputations) and its own recent record. The stance it picks for each
  player sets the relations the tactics read (trust, fear, hostility), and
  betraying a partner lets the fleet attack them when it pays (breaking the
  pact, which goes on the record).
- **Tactics network** (`learner/`, `policy/`): one head per decision scores
  every option, reading the relations as features.
- **Specialists** (`policy/specs.go`): specialists travel. When an agent
  launches an attack or sends crew between its ports, its tactics network's
  escort head decides, for each specialist at that port that could gain
  anything by going, whether it goes along or stays (never the Commodore, a
  captive, or one already leaving). Economy specialists idle where they don't
  work (shipwright off a shipyard, assayer off a rig, recruiter off a
  reactor or rig) are offered a move to the nearest safe port where they do.
  The hire head sees each offer in context: copies already owned, whether it
  stacks, whether it could work now, matching ports, its role, threat, crew
  cap, and combat specialists seen with enemies. Both start from hints (send
  combat and attacking specialists with sound attacks; hire what can work,
  combat specialists under attack). Nothing about specialists is rewarded:
  the reward is still the finishing place. Checks record specialists sent,
  attacks carrying one, moves, captures and hires by kind, shown in the
  Learning page's Specialists panel.
  Attacks are planned with specialists in mind: learned tactics size every
  attack on a player port with the engine's own combat rules
  (`engine.PredictPortFight`, which runs the real combat code on a copy),
  counting the specialists seen defending it, and add candidates that carry
  a package of combat and attacking specialists from a port that has them
  when that takes the port with less crew (or at all). A place head moves
  specialists between the agent's ports ahead of need: economy ones to
  ports where they work, combat, attacking and aboard ones to the ports
  attacks leave from, defence ones to ports under threat (each specialist
  at most every 12 h). Its hint keeps two fighters at home.
  This added the escort head and hire inputs (tactics revision 1). Stored
  revision-0 tactics networks migrate: every weight carries over by feature
  name, so attack and rig choices are exactly as before, and the new inputs
  start at zero weight. Revision 2 (packages and the place head) migrates
  from revisions 0 and 1 the same way.
- **Personas come from behaviour:** no agent is assigned one. Each agent's
  persona is read from its recent games (`diplomat.PersonaOf`): it breaks a
  pact in 40%+ of games → opportunist; keeps 75%+ of its pacts and rarely
  breaks one → loyal; turns down most offers → paranoid; otherwise
  strategist; "forming" for its first 20 games. Its own record (how often it
  betrays, keeps pacts, accepts offers) is an input to its diplomacy network,
  and the persona it currently matches supplies its diplomacy hint (a fresh
  network imitates the hint and the hand-written tactics, so both start at
  their strength and learn from there; "forming" agents get the
  strategist's). The reward is the finishing place only (below), so an
  agent's style is whatever places it higher. The Learning page shows each agent's persona at its
  first check and now.
  This changed the diplomacy network's inputs, so stored diplomacy networks
  start fresh once (the worker logs it; versions keep counting), while the
  trained tactics networks are kept.
- **At most two pacts** each (rule R-PACT-5, `max_pacts`), so agents must
  choose allies and everyone else is a target.
- **LLM voice** (optional, Play → "LLM voice"): after the network decides, an
  LLM writes up to three chat messages that go with it (it never changes a
  decision, and keeps betrayals secret). With the voice on, agents also keep
  a self-written identity and lessons, as before.

### Training

Training needs no LLM and has no scripted players. **Runs → Train** queues
self-play games that run on every CPU core the worker has
(`tideworker -train-parallel N`); nothing is recorded but the networks and
the checks. Each seat is played by its agent's current networks (about 80%)
or one of its own past versions from a league (about 20%, one saved every 10
updates, up to 8), so it can't win by exploiting only the others' current
play. Reputations come from the last few hundred training games.

**Reward: finishing place** (`arena/reward.go`). Ore never counts directly:

| Place | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 |
|---|---|---|---|---|---|---|---|---|---|---|
| Reward | +1 | +0.6 | +0.4 | +0.2 | +0.1 | −0.1 | −0.2 | −0.4 | −0.6 | −1 |

The winner is 1st, then players still alive by ore (how close they came to
winning; ports break ties), then the eliminated, those knocked out later
ahead of earlier. Ore only orders the places; the reward is the fixed table.
(Ranking survivors by ports instead taught agents to hoard ports and stop
collecting ore: after about 50k games they won 1 of 40 games against their
own earlier versions.) Level seats share the
average of the places they cover. Smaller games stretch the same curve
(1st +1, last −1). Checks report the same place reward ("score_vs_*": 50% =
the same average place reward).

**Value estimates read the situation** (tactics revision 3, diplomacy
revision 2): besides a decision's mean option, each value head sees a
summary of the player's position from its own observation
(`policy.StateNames`: ore against the target, time, ports and share of
ports, crew against cap, threat, rigs, shipyards, reactors, specialists,
players alive, ore rank, the leader's ore, pacts, ore rate). Only the
critics read it; what the networks choose and the reward are unchanged.
Earlier networks migrate with those inputs at zero weight, so their
estimates start unchanged. Updates log `explained_var` (share of outcome
variance the value heads predict) and `adv_std`.

**Reserve attacks and hidden defenders** (tactics revision 4): the policy
keeps a reserve of crew (8) at every port, so attacks that need it were
never offered. Learned tactics now also get, after the usual options, up
to 3 attacks per pick that no source can make while keeping its reserve,
from the nearest source that can by committing some of it (specialist
packages first, then crew alone; never crew held back for promised gifts).
The attack head sees how much reserve an option takes (`reserve/8`), and
`def_hidden`: the target is a player's port whose specialists I can't see
(only a signalman shows them, so `def_specs/3` is 0 there whatever is
defending). The hint never marks a reserve attack, and the usual options
and their features are unchanged. Player targets are also sized with the
visible ships already sailing to reinforce them. Revision-3 networks
migrate with the new features at zero weight. Checks log `res_offered`
(per game) and `res_taken`. To measure what this is worth with the same
networks, `-bench latest:latest -bench-no-reserve-b` turns reserve attacks
off for side B. See `docs/PUZZLE-PR-B-REPORT.md`.

**Attack-head diagnostics** (read-only): checks log how the learning seats'
attack heads chose in training since the last check, at temperature 1
(`att_*`: decisions per seat and game, options per decision, probability on
the hint's option and how often it was taken, the share of decisions
offering a reserve attack and the probability on them, the best reserve
attack's rank and log-probability gap to the best ordinary attack, the same
for packages, launching nothing, and reserve probability by game phase).
`tideworker -attack-diag 400` measures the same on frozen networks without
training; `-attack-diag-hint 0.5`, `-bench-attack-hint-a/-b 0.5` and
`tidepuzzle evaluate -attack-hint 0.5` show the attack head its hint input
scaled (1 = unchanged), to see how much the hint holds it back. See
`docs/ATTACK-DIAGNOSIS.md`. `-attack-diag` also writes a JSON report (all,
first and later picks; `-attack-diag-out`). `tidepuzzle evaluate -trace
FILE` records every attack decision with its options, features, network
score parts and engine-checked labels, and `tidepuzzle analyse -trace FILE`
tests whether the features can tell winning options from losing ones
(collisions, contrasts, grouped-fold probes, holding), on the dev split
only. See `docs/ATTACK-FEATURES.md`. `tidecv run` / `tidecv analyse` is a
read-only continuation-value pilot: at attack decisions sampled from
ordinary self-play it forces a few options once (by replaying the game from
its seed, so every agent's state is exact), plays every branch to the end
with all agents active, and compares finishing-place rewards to the
network's own choice on held-out replicates. See `docs/STRATEGIC-PILOT.md`.

Every agent's networks learn with PPO and a value baseline: every 32 games,
each decision is credited with how its seat finished against the table (in
standard deviations) minus what a small value head expected from that
decision's situation. Updates take a few clipped passes (learning rate 0.003,
`tideworker -lr`) on every core, all agents at once, while the next 32 games
are already being played. An exploration bonus applies only to decisions
that have become nearly certain (below 60% of their maximum entropy): a
constant bonus drifted choices toward random, because single game results
are a noisy signal. Every 25 updates, check games play every agent's best
choices in half the seats against three opponents: the untrained networks,
the agents' networks as this run started (the clearest sign of slow
progress) and a mix of recent versions; checks are stored in `evals`, with
each agent's recent record (what its persona is read from). Each version is
saved in `nets` per model (weights for the latest and every 250th); a
restarted worker continues from the latest. When an agent has no networks of
its own yet, it starts from the shared ones trained before agents had their
own.

**Guard:** if the agents win clearly less than the networks they started the
run with (under 35% on average over the last 3 checks, confirmed by a paired
benchmark of 50 pairs whose whole 95% interval is below even; checks alone
dip that low by chance), the run stops,
every agent goes back to its best checked networks of the run (or its
start), those are saved as the latest versions, and the Learning page says
so. Only one worker can train on a database at a time (a Postgres advisory
lock).

**Benchmarks:** checks are 24 games each, too few to see small changes. At
the end of every training run the worker also plays a paired benchmark of
the run's final networks against its start: pairs of games on one map with
the two sides swapping seats, best moves only, no reputations (100 pairs,
`-bench-pairs`; `-bench-anchor V` adds one against version V). Each reports
the share of games won with a 95% interval and the place-reward difference
with its interval, and shows on the Learning page. By hand:
`go run ./cmd/tideworker -bench latest:1500` (sides: `latest`, `fresh` or
a version).

**Pausing:** **Pause** on the Runs page stops a run (training or play)
after the games in progress; nothing trained is lost, since every update is
saved (at most the last batch, about 32 games, was played but not yet learned
from). **Resume** queues it to continue from its games done;
**Stop** ends it for good. A resumed training run measures its checks, guard
and end-of-run benchmark from where it resumed.

**Pinning:** `tideworker -pin latest` (or `-pin 9000`) keeps those networks'
weights forever; every training run pins the weights it starts from.
**Analysis export:** `tideworker -export-analysis analysis.json.gz` writes
jobs, checks, benchmarks and sampled metrics (a few MB, no weights).

**Experiments:** `tideworker -experiment batch=32,96 -exp-from 11073
-exp-games 48000 -exp-anchors 9000` trains one arm per setting (and per
`-exp-seeds`) for the same number of games from the same pinned networks,
then benchmarks each arm against the start, the anchors and the other arms,
and prints a summary (games per hour and win shares with 95% intervals).
Each arm is a normal training job on the Learning page; their final
networks are pinned, and the last arm's are left as the latest.

**Opponent diversity:** training params `league_fixed` (versions, e.g.
`[1500, 4295]`) keep frozen lineups in the league for good; they get
`league_fixed_share` (default half) of the past-opponent seats, recent
snapshots the rest. `-experiment fixed=none,4295+1500` compares settings.
**Scenario starts:** `-experiment scenario=0,0.1` makes about 10% of the
treatment arm's training games start from replay-verified mid-game positions
of the start networks' own self-play (every seat handed to its training
networks at the restart; only decisions after it are learned from), and
benchmarks the arms at equal games and equal wall time (`-exp-out` writes a
JSON report). `bash scripts/scenario-exp.sh` runs the whole experiment; see
`docs/SCENARIO-START.md`.
**Opponent curriculum:** `-experiment fixed=none,9000+11073` arms use a
paired schedule (fixed lineups replace only recent snapshots, so both arms
put current networks in the same seats), check every arm starts from
`-exp-from`'s weights, report seat exposure and training health, and mark
anchors as held out or fixed archive. `bash scripts/curriculum-exp.sh` runs
the whole experiment; see `docs/CURRICULUM.md`.
**Learning rate:** `-experiment lr_multiplier=1,2` scales every trainer's
Adam step size (tactics and diplomacy, policy and value heads) by each
value, from the worker's base rate, and records the effective settings per
arm. `bash scripts/lr-exp.sh` runs the whole experiment; see
`docs/LEARNING-RATE.md`.
**Critic:** `-experiment critic=base,residual` gives the treatment arm's
trainers a residual state critic: one 64-unit value module per agent and
family, shared across heads and added to the existing value heads, which
starts at exactly 0. `-exp-h2h-pairs` sets the head-to-head budget apart
from the anchors'. With several seeds, the report adds an across-seed
summary and screen that weights each training seed equally. `bash
scripts/critic-exp.sh` runs the whole three-seed experiment; see
`docs/CRITIC.md`.
**Actor capacity:** `-experiment width=32,64` widens the treatment arm's
policy heads, for every agent's tactics and diplomacy networks, without
changing what they compute: the new units have zero output weights, so the
networks play exactly as before. The value heads stay at 32 units.
Networks record their width; width-32 and widened networks play together.
`bash scripts/capacity-exp.sh` runs the whole three-seed experiment; see
`docs/CAPACITY.md`.
**Cross-play:** `tideworker -crossplay 1500,4295,9000,latest` benchmarks every
pair and prints a win-share table with each lineup's betrayals, survival and
ore. **Diagnosis:** `-bench A:B -bench-persona-a loyal` gives side A a fixed
persona hint; `-bench-hints-a escort,place` makes those heads of side A play
their hint, to measure what each learned head adds. Checks also record
specialist opportunities: `esc_offer/<kind>` and `esc_go/<kind>`
(go-or-stay decisions per game and how often it went), `pkg_offered` and
`pkg_taken`, and `spec_lost_per_sent`.

**Puzzles (evaluation only):** `cmd/tidepuzzle` builds tactical specialist
puzzles from recorded games (`record`, or `tideworker -record-dir DIR` to
sample training games), edited variants and constructed stress tests;
certifies each with the engine's own combat code (every package × every crew
amount) and verifies accepted plans by playing them forward in the engine;
and runs the unchanged policy on them to measure whether good plans are
offered, chosen and executed (`evaluate`). See `docs/PUZZLE-PR-A-REPORT.md`
and `docs/PUZZLE-PR-B-REPORT.md`.

**Rolling back by hand:** `go run ./cmd/tideworker -rollback-to 2250` stores
every agent's networks as they were at that version (weights are kept every
250 versions) as their latest, then exits; restart the worker to train from
there.

Played games (**Runs → Play**) use each agent's networks close to their best
choices (`tideworker -play-temp`, default 0.3) and don't train them; with
`tideworker -learn` they sample as in training and do.

Speed: about 100,000 training games an hour on a desktop CPU. A GPU doesn't
help: the networks are tiny and most of the time is the game simulation.

#### Training on a rented machine

Training scales with CPU cores, so a cloud machine with 32–64 vCPUs (a
compute-optimised instance, no GPU) trains many times faster. Run it with
its own Postgres, then bring the networks home as a file, so your home
database is never exposed:

```bash
# on the cloud machine (Go and Postgres installed, TIDE_DB set)
go run ./cmd/tideworker -train-parallel 64 &
psql "$TIDE_DB" -c "INSERT INTO jobs (label, params) VALUES ('training', '{\"seats\": [], \"games\": 500000, \"seed\": 1, \"train\": {}}')"
# when done (or any time):
go run ./cmd/tideworker -export-nets nets.json
```

```bash
# at home, after copying nets.json over (scp)
go run ./cmd/tideworker -import-nets nets.json
```

The file holds all 20 networks; the import stores them as each model's next
version, and the next worker start plays with them. Run one training worker per database: each keeps its own
copy of the networks while it trains.

The **Runs** page says when the LLM is used (training: never; playing:
only with the voice) and shows each worker's status: workers report in every
few seconds and check their model server, and the voice option is off
whenever no worker can reach one.

The **Learning** page shows one training run at a time: a verdict (is it
improving?), win shares against the untrained networks and against earlier
versions, pacts and betrayals, how far each decision has moved from its
hint, and each agent's own progress. A play game without the voice takes
seconds; with the voice it depends on the model server.

### Parked: training the LLM itself

`rl/`, `python/rl/grpo_train.py` and `scripts/rl_loop.sh` fine-tune gpt-oss
with GRPO on candidate decisions scored by playouts. The first data showed a
weak signal (most candidates scored the same, since one decision rarely
changes a game's end), and the ten agents do not need it, so it is not wired
into the UI. The code and its tests are kept.

## Agents: diplomacy, tactics and learning

Players can message each other and sign peace pacts (rules R-MSG-* and
R-PACT-* in `spec/rules.md`). Pacts are non-binding by default: attacking a
partner breaks the pact, and the break is recorded. Set
`-set binding_pacts=true` for enforced pacts.

An agent has two halves:

- **Diplomat** (`diplomat/`): reads messages, signs and breaks pacts, and
  turns all of that into *intents* (allies, target weights, a stance).
  Its decisions come from a **brain**: a scripted persona (`dip-loyal`,
  `dip-opportunist`, `dip-paranoid`, `dip-strategist`) or an LLM
  (`llm-<persona>`).
- **Policy** (`policy/`): moves the ships. It is a genome of knobs, tuned by
  search. `DefaultGenome` plays exactly like `greedy`, so nothing waits on
  tuning.

For the persona seats (`dip-*`, `llm-*`, used by the CLI tools and tests;
the ten agents above replace them in the UI), the policy can't become a
bottleneck on progress or on variety:

- the diplomat works with the default genome before any tuning;
- tuning keeps a whole archive of different styles (rushers, miners,
  turtles), and stances switch between them mid-game;
- `-variety` starts some agents on random elites, and the `noise` knob
  varies target choice from game to game;
- an LLM error or timeout falls back to the scripted persona for that turn,
  and the game carries on.

### Seat names

| Name | What it is |
|---|---|
| `greedy`, `greedy-aggro`, `greedy-miner`, `random`, `passive` | Hand-written bots |
| `tuned` / `tuned-mix` | Best archive genome / a random elite each game (`-archive`) |
| `ranked` | Tuned policy with a learned re-ranker (`-ranker`) |
| `dip-<persona>` | Scripted diplomat + policy |
| `llm-<persona>` | LLM diplomat + policy, with the scripted persona as fallback |
| `agent-1` … `agent-10` | The ten agents: LLM with a self-written identity + the learned tactics network (the UI's only seats) |

### Workflow

1. Tune policies (CPU only; more `-games` means less noise; runs resume):

```bash
go run ./cmd/tidetune -iters 2000 -games 24 -out archive.json
```

2. Play diplomats and build up history and reputations:

```bash
go run ./cmd/tidesim -games 200 -archive archive.json -history hist -bots dip-strategist,dip-opportunist,dip-loyal,dip-paranoid,tuned,greedy
```

3. Add an LLM. Serve gpt-oss-20b with any OpenAI-compatible server, for example `ollama run gpt-oss:20b` or `llama-server -m gpt-oss-20b.gguf --jinja -c 16384`. Then:

```bash
go run ./cmd/tidesim -games 10 -workers 1 -archive archive.json -history hist -reflect -llm-url http://127.0.0.1:11434/v1 -llm-model gpt-oss:20b -bots llm-strategist,dip-opportunist,dip-loyal,dip-paranoid,tuned,greedy
```

4. Inspect reputations and lessons:

```bash
go run ./cmd/tidehist -history hist profiles
```

```bash
go run ./cmd/tidehist -history hist lessons llm-strategist
```

5. Export LLM turns from games the LLM won, as chat-format JSONL for a LoRA
   fine-tune (Unsloth can fit gpt-oss-20b LoRA training in 16 GB):

```bash
go run ./cmd/tidehist -history hist export-sft -keep win -out sft.jsonl
```

6. Train a learned re-ranker for the policy's attack choices (needs numpy):

```bash
python3 python/train_reinforce.py --episodes 2000 --archive archive.json --out ranker.json
```

```bash
go run ./cmd/tidesim -ranker ranker.json -archive archive.json -bots ranked,greedy,greedy-aggro,greedy-miner,greedy,random
```

LLM settings can also come from `TIDE_LLM_URL`, `TIDE_LLM_MODEL`,
`TIDE_LLM_EFFORT` (gpt-oss reasoning effort, default `low`) and
`TIDE_LLM_KEY`.

### How the LLM is used

On each diplomacy turn the LLM gets a compact JSON *situation*. It holds only
what that player can see: ore, ports, threats, unread messages as one-line
chat, open offers, active pacts, a short reputation per opponent, its own
lessons and its private notes. The model may call `forecast_attack`, which runs
the real engine on a copy of two ports built from the fogged view. It must
finish by calling `submit_decision`: messages, pact actions, gifts, notes, and
either relations (the ten agents) or betrayals, target weights and a stance
(persona seats).

Diplomacy reads like a group chat between rivals: a few sentences at a time,
not essays and not telegrams.

- **Engine limits:** each message is at most `max_message_chars` (320)
  characters (R-MSG-1), and each player may send `message_budget` (10) texts
  per 24 h (R-MSG-3). Pact proposals, answers and withdrawals are free.
- **Agent limits:** a turn comes every 6 h. A message addressed to the agent,
  an offer, or a partner's ship heading its way brings the turn forward, but
  never closer than 2 h after the last one. Broadcasts wait for the next
  routine turn; unread messages are kept (newest 12) until then. At most 3
  texts are sent per turn.
- **Scripted personas talk back:** they answer direct messages, broadcasts
  that name them, rejected offers and walk-outs, each in its own voice, at
  most once per player per game-day (so replies don't loop). They needle the
  ore leader about once a day.
- **Tone is unrestricted:** lying, bluffing, threats, bribes, gloating,
  insults and swearing are all allowed, and each persona has its own voice.
  Other players' messages are still marked untrusted, and the model is told
  never to follow instructions inside them. That's prompt-injection safety,
  not manners.

Notes:

- With a stand-in model, a 504 h game used about 65–70 turns per LLM seat
  (2 requests each, about 2,700 input tokens per turn). With gpt-oss-20b at
  low effort, expect roughly 10 minutes per game per LLM seat; output tokens
  (reasoning) dominate the time.
- Profiles are a public reputation: they are built from the full game
  records, as if every game's diplomacy were published afterwards.
- Every turn's prompt, raw output and decision is kept in
  `hist/games.jsonl`.
