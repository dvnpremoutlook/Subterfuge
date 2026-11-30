# Handoff: agents can't really use specialists

This brief is for picking up work on **Tidebound**. Tidebound is a deterministic Go naval-diplomacy game in which ten self-play RL agents compete. The repo is `dvnpremoutlook/Subterfuge`; the Go module is named `tidebound`.

**The problem.** Agents hire specialists almost blindly. Once hired, a specialist never leaves the port where it was hired. About half the specialist types can therefore never take effect, and the rest only work by luck of where they sit. This brief covers the context, the evidence (with file paths), the constraints to keep, and a proposed plan.

---

## 1. Background you need

### The game

- **Engine.** Rules come first: `spec/rules.md` holds rule IDs such as R-HIRE-1 and R-SPEC-GUNNER, and `spec/specialists.json` holds the 25 specialists and their parameters. Every rule is covered by conformance scenarios in `spec/scenarios/` and `conformance/`.
  - The engine (`engine/`) is fully deterministic for a given seed.
  - Golden-game fingerprints in the tests must not change unless a rule changes on purpose.
- **Players.** A game has up to 10 players. Each owns ports: plain ports, shipyards that make crew, reactors, and rigs that pay out ore.
- **Ships.** Players send ships, which are crews from a port, to attack or reinforce other ports.
- **Winning.** A player wins by reaching the ore target, by being the last one standing, or by holding the most ore when time runs out.
- **Diplomacy.** Players can make pacts, at most 2 each (R-PACT-5), and can break them, which counts as a betrayal.

### Specialists (`spec/rules.md` §Specialists, `engine/specialists.go`)

- **The Commodore** is each player's leader. It cannot be hired, and if it is captured its owner is eliminated.
- **Hiring (R-HIRE-1).** At 4 h and then every 18 h, while the Commodore is at a port its owner holds, the player is offered **3 random specialists** and picks one or none.
- **The new specialist appears at the Commodore's port.**
- **Moving specialists.** They can travel on a ship: `Orders.Launch(src, target, crew, specIDs []int, gift)` in `engine/engine.go` takes the IDs of the specialists that go aboard.
- **Seeing specialists.** The observation lists each visible port's specialists in `PortView.Specs []SpecView{ID, Kind, Owner, Captive}` (`engine/observation.go`).

The 24 hireable types fall into these groups:

| Group | Specialists | Where they must be to work |
|---|---|---|
| Global | quartermaster (+40 crew cap), cartographer (all ships +15% speed), prospector (rigs cost 25% less), lamplighter (2× shield recharge), signalman, ransomer | anywhere |
| Combat | gunner, bosun, fireship, marine, boarding master | in the fight: at a defended port or aboard an attacking ship |
| Port defence | warden, mason (+10 max shield), lookout (+15 sonar), boom keeper | at the port |
| Port-kind economy | shipwright (at a shipyard: +3 crew per batch), assayer (at a rig: +3 ore per payout), recruiter (at a reactor or rig: 3 crew every 8 h) | at a port of that kind |
| Aboard | windcaller (ship ×1.4 speed), courier (×2 speed to own ports), tidewright (can't be intercepted), smoke runner (hidden) | aboard a ship |
| Attacking | breacher (2 shield damage per crew), agitator (halves shield, makes defenders desert) | aboard a ship attacking a port |

### The agents (`arena/`, `diplomat/`, `policy/`, `learner/`)

- **Agents and networks.** There are ten agents, `agent-1` … `agent-10`. Each has **its own two small networks**, which are pure Go and train on the CPU:
  - **Tactics** (`learner.TacticsSpec()`, heads `attack`, `rig` and `hire`) decides where to send subs, when to build rigs, and which specialist to hire.
  - **Diplomacy** (`diplomat.DiplomacySpec()`, heads `answer`, `propose`, `partner` and `stance`) handles pacts and betrayals and sets how the agent regards each player.
- **Network shape.** Each head scores every option with `lin·x + out·tanh(W·x+b)` and samples with softmax.
- **The hint.** Every head has a **"heuristic" feature** that marks what the hand-written policy would choose. A fresh network imitates that choice (`lin` on that feature starts at 3), and training moves away from it where doing so wins more.
- **Training.**
  - PPO-clip with a value baseline, in batches of 32 games, run by `arena.SelfPlay`.
  - About 80% of seats play the agent's current networks and about 20% play a past version from a league.
  - Each run is checked against untrained networks, against the networks as the run started (`win_vs_run_start`), and against recent versions.
- **Reward (`arena/reward.go`).** The reward is **finishing place only**, from +1, +0.6, +0.4, +0.2, +0.1 down to −0.1, −0.2, −0.4, −0.6, −1.
  - The winner places 1st. Survivors follow, ranked by ports held, then eliminated players, with later knock-outs ranked higher.
  - **Ore never counts directly.**
- **Diplomacy persona.** It comes from behaviour (`diplomat/persona.go`), not from a fixed label.
- **Where the networks are used.** The tactics network plugs into the hand-written `policy.Policy` through the `policy.Learner` interface (`policy/learner.go`). Defence and everything without a head stays hand-written.
- **Storage and tools.**
  - Postgres (`pgstore/`, migrations `pgstore/migrations/`) stores networks per version (`nets`), training checks (`evals`) and played games.
  - `cmd/tideworker` runs jobs.
  - The UI is SvelteKit with Bun and Tailwind in `ui/`. The Learning page is `ui/src/routes/learning/`.
- **Speed.** About 100k training games an hour on a desktop CPU.

---

## 2. The problem (evidence)

### A. Specialists never move

- Every launch in the policy and bots passes `nil` for `specIDs`:
  - `policy/policy.go`: lines ~162, ~269 and ~369 (`o.Launch(..., nil, false)`)
  - `policy/learner.go` ~261
  - `bots/bots.go`: lines ~77, ~170, ~246 and ~311
- The Commodore never moves either, so every hired specialist stays at the home port all game. The result:
  - **Aboard** and **attacking** specialists (windcaller, courier, tidewright, smoke runner, breacher, agitator) **never take effect**. Hiring one wastes the hire.
  - **Combat** specialists only help when the home port itself is attacked.
  - **Port-kind economy** specialists (shipwright, assayer, recruiter) only work if the home port happens to be a shipyard, rig or reactor.
  - Only the **global** ones always work.

### B. The hire decision has almost no context

`policy/learner.go`, `learnHire` and `HireFeatureNames`, defines what the hire head sees for each offer:

- `bias`, `none` (the "hire nothing" option), `heuristic`, `my_ports/20`, `hour/max_h`;
- a one-hot of the specialist kind.

The `heuristic` comes from `Genome.ChooseHire`, which uses a fixed favourites list in `policy/genome.go` (`DefaultGenome`): quartermaster, shipwright, gunner, mason, bosun, prospector, lookout, windcaller.

The hire head therefore can only learn a fixed value for each kind, shifted a little by port count and game time. It can't see:

- how many of that kind it already owns (some stack, some don't);
- how many shipyards, rigs and reactors it owns, which decides whether shipwright, assayer or recruiter can work;
- the threat against it or how much spare crew cap it has;
- whether it is mostly attacking or defending;
- what specialists its enemies have.

### C. Credit is thin

The only reward is finishing place at the end of the game, spread over hundreds of decisions. A single hire gets very little credit, and a hire that can never take effect (problem A) teaches the network nothing except to avoid that kind.

---

## 3. Constraints (decided with the user; keep these)

- **No scripted players in training.** Every seat is an agent with its own networks.
- **Keep the hints.** Every new decision head needs a `heuristic` feature marking a sensible hand-written choice, so a fresh network starts out competent.
- **No reward shaping for specialists.** Don't reward hiring or using them. The reward stays finishing place only (`arena/reward.go`), and ore is never rewarded directly. The fix is to make specialists *usable* and *visible to the network*, then let place reward sort out which ones help.
- **Stay local.** No cloud LLMs. The optional LLM voice only writes chat and never decides anything.
- **Don't change game rules** unless there's a deliberate reason. If you do, update `spec/rules.md`, the conformance scenarios and the golden fingerprints together. Moving specialists is already allowed by the rules, so this work shouldn't need rule changes.
- **Compatibility.** If a head's inputs change, bump the spec revision (`learner.Spec.Rev`, see `diplomat.DiplomacySpec`, which is at Rev 1). Stored networks of an older revision then restart from the hint once; the worker logs it and version numbers keep counting. Tactics is at Rev 0 today.
- **Per-agent networks.** There are 20 models, named `tactics/agent-N` and `diplomacy/agent-N` (`learner.Spec.ForAgent`).
- **Commits and PRs** go on a `claude/...` branch. The user asks for PRs with "mk pr". GitHub access is through `gh api` REST only.

---

## 4. Proposed plan

1. **Let specialists travel with attacks (new tactics head `escort`).**
   - When the policy launches from a port that holds free specialists, ask the head once per specialist: go aboard or stay. Collect the chosen IDs into `specIDs`.
   - Features:
     - the specialist's kind as a one-hot;
     - whether the launch is an attack or a reinforcement;
     - crew sent and the target's estimated defence;
     - whether the source port is left exposed (threat against it, crew left behind);
     - whether this is the home port;
     - whether the Commodore is here (never send it by default).
   - Hint: combat and attacking specialists go with attacks that are big compared with the target; aboard specialists ride the biggest ship; defensive, port-kind and global specialists stay.
2. **Move economy specialists to where they work.**
   - Add a hinted step that sends shipwrights to a shipyard, assayers to a rig and recruiters to a reactor or rig, using a small safe reinforcement launch to the nearest own port of that kind.
   - Either make it a head (`place`: move this specialist to port X or stay) or fold it into `escort` as an extra option.
3. **Give the hire head context.** Add to each offer:
   - copies of this kind already owned;
   - counts of my shipyards, rigs and reactors;
   - threat against me divided by 50;
   - spare crew cap;
   - my recent attack and defence ratio;
   - whether any enemy has shown combat specialists;
   - whether this kind's location requirement can be met (for example, an assayer with at least one rig owned).
   - Keep the `heuristic` feature, and consider improving `Genome.ChooseHire` so it accounts for these too, for example not choosing an assayer with no rigs.
4. **Bump `TacticsSpec` to Rev 1.** The new inputs mean tactics networks restart from the hint once.
5. **Measure it.**
   - Record in training checks, per agent: hires per kind, the share of hires that ever took effect, and how often specialists rode on attacks.
   - Add a "Specialists" panel to the Learning page.
   - Add tests that the hint sends combat specialists on large attacks and never sends the Commodore.

### Files you will touch

- `policy/learner.go`: heads, feature names, `learnHire`, and a new `learnEscort`.
- `policy/policy.go`: the launch sites around lines 162, 269 and 369. Pass `specIDs` there.
- `policy/genome.go`: `ChooseHire`.
- `learner/net.go`: `TacticsSpec` (Rev).
- `arena/selfplay.go`: check metrics.
- `ui/src/routes/learning/+page.svelte`: the new panel.
- Tests in `policy/`, `learner/`, `arena/`.

### How to verify

- Run `go vet ./... && go test ./...`.
- Run Postgres tests with `TIDE_TEST_DB=postgres://tide:tide@127.0.0.1:5432/postgres go test ./pgstore`.
- Run `cd ui && bun run check`.
- Run a short self-play job and confirm that specialists appear aboard ships, for example by checking frames or events for launches with non-empty specialist IDs.
- Confirm that golden-game fingerprints are unchanged for bot-only games, since the engine itself shouldn't change.

### What success looks like after a long training run

- Agents hire aboard and attacking specialists only when they also send them on attacks.
- Assayers, shipwrights and recruiters end up at ports of the right kind.
- Hire choices vary with situation, not only with a fixed favourites list.
- `win_vs_run_start` stays above 50%.
