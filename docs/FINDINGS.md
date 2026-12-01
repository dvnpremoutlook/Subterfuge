# Tidebound: training findings so far

**What this is.** A self-contained summary for someone who has never seen the project: what the game is, how the AI agents are built and trained, what each training run showed (with numbers), what was fixed, where things stand now, and what to try next.

Repository: `dvnpremoutlook/Subterfuge` (Go module `tidebound`). As of 1 Dec 2026, everything up to PR #19 is merged into `main`.

---

## 1. The game in one page

**Tidebound** is a deterministic, real-time naval strategy game with diplomacy for up to 10 players. It is written in Go, and the rules are specified in `spec/rules.md` with conformance tests.

- **Map and ports.**
  - The map is a set of **ports**: plain ports, **shipyards** (make crew), **reactors** (raise the crew cap) and **rigs** (pay ore).
  - Each port is owned by a player or is unowned ("dormant").
- **Crew and ships.**
  - Ports hold **crew**, the units of force.
  - A player sends crew from a port as a **ship** to another port: to capture it (dormant or enemy) or to reinforce it (own).
  - Ports have **shields** that absorb attackers.
- **Ore and winning.**
  - Rigs pay **ore** every 24 hours.
  - A player wins by reaching the ore target, by being the last player alive, or by holding the most ore when time runs out (about 300 game hours).
- **Elimination.** A player is eliminated if their **Commodore** (leader unit) is captured, or if they have no ports and no ships.
- **Diplomacy.** Players message each other and make **pacts** (at most 2 each). Breaking a pact is a **betrayal** and goes on the player's public record (reputation).
- **Specialists.** Every 18 hours a player is offered 3 random **specialists** and may hire one. There are 24 kinds:
  - **combat:** gunner, bosun, fireship, marine, boarding master;
  - **attacking:** breacher, agitator;
  - **aboard a ship:** windcaller, courier, tidewright, smoke runner;
  - **economy at a matching port:** shipwright at a shipyard, assayer at a rig, recruiter at a reactor or rig;
  - **defence at a port:** mason, warden, boom keeper, lookout;
  - **global:** quartermaster, cartographer, prospector, lamplighter, signalman, ransomer.

  A specialist only has an effect where its rule says. A specialist sent with an attack that loses is captured.
- **Fog of war.** Players only see within sonar range of their own ports.

---

## 2. The agents

- **Players.** Ten agents, `agent-1` … `agent-10`. Every training game has all ten.
- **Networks.** Each agent has **its own two small neural networks** (20 models in total). They are written in pure Go and train on the CPU; the hidden layer is 32 wide.
  - **Diplomacy network** (`diplomat/netbrain.go`). Its heads are `answer` (accept, reject or wait on pact offers), `propose`, `partner` (keep, withdraw or betray an ally) and `stance` (how to regard each player: friendly … target). It is at spec revision 1.
  - **Tactics network** (`learner/`, `policy/`). Its heads are:
    - `attack`: where to send crew, including specialist "packages";
    - `rig`: build or save for rigs;
    - `hire`: which specialist to hire, with context about the agent's situation;
    - `escort`: whether a specialist goes along with a launch;
    - `place`: whether to move a specialist to another own port.

    It is at spec revision 2.
- **How a head chooses.** Each head scores every option with `lin·x + out·tanh(W·x + b)` and samples with a softmax.
- **Hints.** Every head has a `heuristic` input that marks what a hand-written policy would do. A fresh network starts by imitating it (weight 3) and learns away from it.
  - **"Hint match"** is the share of choices that still follow the hint. Lower means more of the network's own play.
- **Personas come from behaviour.** No agent is assigned one. It is read from its recent record:
  - **opportunist:** breaks a pact in 40% or more of games;
  - **loyal:** keeps 75% or more of pacts and breaks one in under 15% of games;
  - **paranoid:** accepts under 35% of offers;
  - **strategist:** otherwise;
  - **forming:** fewer than 20 games so far.

  The agent's own record is an input to its diplomacy network, and the persona it currently matches picks its diplomacy hint.
- **Optional LLM voice.** It only writes chat text in played games and never decides anything.

## 3. Training

- **Algorithm.** Self-play PPO (clipped), 3 epochs per update, learning rate 0.003, 32 games per update. Each update trains all 20 models at once.
- **Seats.** About 80% of seats play the agent's current networks (and learn from them). About 20% play a past version from a pool of 8, saved every 10 updates.
- **Advantage.** A decision's advantage is the seat's reward, standardised against its table, minus a value-head estimate. Advantages are fixed for an update's epochs.
- **Exploration bonus.** It applies only to decisions below 60% of their maximum randomness (the "entropy floor").
- **Reward: finishing place only.**

  | Place | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 |
  |---|---|---|---|---|---|---|---|---|---|---|
  | Reward | +1 | +0.6 | +0.4 | +0.2 | +0.1 | −0.1 | −0.2 | −0.4 | −0.6 | −1 |

  - The winner is 1st.
  - Players still alive come next, **ranked by ore**, with ports breaking ties.
  - Eliminated players come last, with those knocked out later ranked higher.
  - Ore only orders the places; it is never a reward itself.
- **Checks** run every 25 updates, 24 games against each opponent: untrained networks, the run's starting networks, and recent past versions.
  - Each reports the share of games won by the current networks, where 50% means even.
  - They also record pacts, betrayals, behaviour and specialist use.
- **Guard.** If wins against the run's start average under 35% over 3 checks, the run stops and every agent reverts to its best checked networks.
- **Benchmarks** (added in PR #18). Pairs of games on the same map with the two sides swapping seats, best moves only. They report the win share with a 95% interval.
  - One runs automatically at the end of every run, against the run's start.
  - `tideworker -bench A:B` runs one by hand.
  - **The benchmarks are the trustworthy measure**; the 24-game checks are noisy (about ±20%).
- **Speed and storage.**
  - Speed is about 77–110k games an hour on a 24-thread desktop CPU. A GPU doesn't help because the networks are tiny.
  - Networks are stored per version in Postgres. Weights are kept for the latest version and every 250th; metrics are kept for every version.
- **Tools.**
  - `-rollback-to V` restores a version.
  - Runs can be paused and resumed.
  - A database lock allows only one trainer.

---

## 4. Findings, run by run

### 4.1 Early 50k-game run (shared networks, before per-agent networks)
- **Against untrained networks:** wins rose from 58% to 98–100% by about 10k games, and score share rose from 0.53 to 0.72.
- **Against past versions:** flat at 51–54% after 10k games.
- **Cause found later:** a constant exploration bonus pushed the diplomacy network toward random play.
  - Stance randomness reached its maximum (1.59–1.61 of 1.61).
  - Hint match fell from 83% to about 20% within 50–100 updates.
- **Fix:** an entropy floor (the bonus only applies to near-certain decisions), a lower learning rate (0.01 → 0.003), and a bigger batch (32).

### 4.2 Run #3: first run with 20 per-agent networks
- **Starting point:** the agents' networks were copied from the shared networks, which had **already collapsed to random diplomacy**.
- **Learning was very slow:** about 25 own seats per update gave a policy change of KL ≈ 0.0001 per update.
- **Checks:** wins against past versions averaged 49.5% ± 9.7 over 25 checks, which says nothing. Past versions were only 10–80 updates old, so this check can't see slow progress.
- **Tactics stayed strong:** 100% against untrained networks.
- **Fixes:**
  - start diplomacy fresh (revision bump);
  - add a check against the run's starting networks;
  - read personas from behaviour.

### 4.3 Run #4: reward ranked survivors by ports (87k games) ❌
- **What happened:** the agents learned to **hoard ports and stop collecting ore**. Replay games, 40 for each pairing:

  | Agents | Record | Their ore | Opponent's ore | Their ports | Game length |
  |---|---|---|---|---|---|
  | v1500 vs untrained | 39–1 | 131 | 48 | 10.8 | 207 h |
  | v3357 vs untrained | 13–27 | **31** | 84 | **12.7** | 397 h |
  | v3670 vs v1500 | **1–39** | 10 | 144 | 11.9 | 185 h |

- **Other signs:** pacts per game rose from 36 to 58, and games doubled in length with 9 of 40 timing out.
- **Lesson:** a proxy that ranks the places below 1st (ports) became the agents' goal in place of winning. A reward tie-breaker must agree with the actual win condition.
- **Fix:** survivors are ranked by ore (PR #17). The guard and rollback tools were added at the same time.

### 4.4 Run #5: first specialist version (10k games, started from the run #4 networks)
- Specialists sent per game rose from 7.9 to 12.7, and 5–6% of attacks carried one.
- Captures were high: 1.4–2.2 per game.
- The run was too short, from too damaged a start, to judge.

### 4.5 Run #6: ore ranking, no rollback (20k games) ✅
- **Recovery was fast:** wins against untrained networks went from 50% to 100% within about 1,300 games, and wins against the run's start went to 100%.
- **Replays of v4295, 40 games each:**
  - **40–0** against untrained networks, and **40–0** against v3670;
  - **29–11** against v2250, **26–14** against v1500, and **24–16** against v4000.
- **The decline started earlier than the checks showed:** v2250 was already worse than v1500 (13–27). This is why benchmarks were added.
- **Personas spread out:**
  - opportunist: agents 5, 6, 7 and 10;
  - loyal: agents 2 and 9;
  - paranoid: agents 1 and 4;
  - strategist: agents 3 and 8.
- **Specialists:** the agents hired economy and global specialists (lamplighter, assayer, shipwright, prospector, quartermaster). Aboard and attacking kinds were 2% or less, and only 1.5–2.5% of attacks carried a specialist.

### 4.6 Specialist part 2 (PR #18), tried on a copy of the data
- **New pieces:**
  - a fight predictor (the engine's own combat code run on a copy);
  - attack sizing that counts the defenders' specialists;
  - attack candidates with specialist packages;
  - a `place` head that moves specialists between own ports.
- **Result on a 960-game run:** 5–6% of attacks carried specialists (4–5% planned around them), up from 1.5–2.5%, with about 5 moves and 0.7 captures per game.

### 4.7 Run #8: 200k games, with a 3-hour pause (latest data) ✅ then flat
- **Benchmarks, 200 paired games each:**

  | Matchup | Won | 95% range | Place reward diff |
  |---|---|---|---|
  | **latest (v11073) vs v4250** (run #6's best) | **70%** | 63–75% | +0.12 |
  | latest vs v1500 | **73%** | 66–79% | +0.26 |
  | v7000 vs v4250 | 61% | 54–67% | +0.11 |
  | v9000 vs v4250 | 62% | 56–69% | +0.15 |
  | latest vs v7000 | 55% | 48–61% | +0.05 |
  | latest vs v9000 | **48%** | 41–55% | −0.03 |
  | v4250 vs v1500 | 58% | 51–65% | +0.13 |

  - **Clear progress early in the run, then a plateau from about v9000.** The last roughly 2,000 updates (about 65k games) added nothing measurable.
  - The automatic end-of-run benchmark read 49%, about even. That is expected, because a resumed run measures from where it resumed.
- **Health:** checks against untrained networks were 100% all run long, and the guard never fired.
- **Personas converged:** 8 of 10 agents are opportunists (breaking a pact in 44–67% of games), agents 3 and 9 are paranoid, and none are loyal or strategists. Betrayals per game went from about 1.5 mid-run to about 4.
- **Specialists:**
  - 5–7% of attacks carried one, drifting down, and 4–7% were planned around one;
  - captures were about 1 per game, up from 0.7;
  - the `place` head left its hint (54% → 18% match) and made 7–11 moves a game;
  - the most hired kinds were assayer 12%, gunner 11%, ransomer 8.5%, boom keeper 7.6% and mason 6.7%.
- **Diplomacy:** the stance head almost never follows its hint (1–2%). Its randomness is about 1.1–1.2, so it isn't random but makes its own choices.
- **Throughput:** about 77k games an hour, against about 100–110k before the specialist planning. The likely cause is fight predictions for every target; it hasn't been profiled.

---

## 5. Where things stand
- **Strength:** the agents are the strongest they have been. The latest beats every saved earlier version, including all pre-bug versions, by clear margins.
- **Plateau:** training has levelled off for the current setup.
- **Open issues:**
  1. **Plateau.** The most likely cause is a weak learning signal per agent: each agent learns from only about 25 of its own seats per update, with one end-of-game number spread over hundreds of decisions.
  2. **Persona convergence.** Almost everyone became an opportunist. This could be optimal play, or a self-play monoculture: the past-version pool contains only recent versions of the same agents.
  3. **Specialists are underused.** Fewer than 7% of attacks carry one. The agents may correctly judge them as low value, or the planning and estimates may not yet make them worthwhile.
  4. **Throughput** dropped by about 25–30% with specialist planning.
  5. **Data dumps** reached 131 MB, which exceeds GitHub's 100 MB file limit, because every version's metrics are kept.

## 6. Recommended next steps
1. **Bigger batches per update.** Raise `batch` from 32 to 96 games. Each agent then sees 3× more of its own seats per update. Compare with benchmarks: end against start, and against v9000/v11073.
2. **Opponent diversity.** Keep a few frozen versions with different personas (an earlier loyal or strategist agent, for example v4295 or v1500) permanently in the past-version pool.
3. **Profile the policy** (CPU profile of self-play) to recover throughput. Fight predictions could be cached per check-in, since a target's crew rarely changes between candidates.
4. **A slim export for analysis**: jobs, checks, benchmarks and every 250th version's metrics only, a few MB.
5. **Later:** better credit assignment. The value estimate currently sees only the mean of a decision's options; a richer state summary or per-time-step returns could help. The review in §7 suggests freezing advantages first, which is done, and then measuring before adding complexity.

## 7. Engineering notes and decisions (keep these)
- **Agreed with the owner:**
  - no scripted players in training;
  - **keep the hints**;
  - **no reward shaping** (no bonuses for pacts, hires or specialist use), with finishing place as the only reward;
  - stay local (no cloud LLMs);
  - no game-rule changes without agreement.
- **Determinism:** same seed, same game. Bot-only golden games must stay identical.
- **Revisions and migration:** when a head's inputs change, bump its spec revision. Stored networks migrate by input name: unchanged inputs keep their weights exactly, and new inputs start at zero.
- **External code review findings:**
  - **fixed:** checkpoint validation, safe import, frozen PPO advantages, one-trainer lock;
  - **not done yet (low impact so far):** atomic checkpoints with crash-exact resume (at most one batch is lost now), and optimizer, league and reputation state being reset on resume.
- **Measuring:** trust paired benchmarks of 200 or more games with intervals. Single 24-game checks swing by ±20%.

## 8. Useful commands
```bash
go run ./cmd/tideworker                          # worker: runs training/play jobs from the UI
go run ./cmd/tideworker -bench latest:9000       # paired benchmark (sides: latest, fresh, or a version)
go run ./cmd/tideworker -rollback-to 9000        # make version 9000 the latest again
cd ui && bun run dev                             # UI: Runs (start/pause/resume), Learning (checks, benchmarks, specialists, personas)
go vet ./... && go test ./...                    # tests
```
To share data for analysis, export a dump and split it if it's over 100 MB:
```bash
pg_dump -Fc --exclude-table-data=frames --exclude-table-data=events "$TIDE_DB" > tidebound.dump
split -b 90M tidebound.dump tidebound.dump.part-
```
