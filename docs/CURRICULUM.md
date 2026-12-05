# Opponent-curriculum experiment (Experiment 3)

**Hypothesis.** Replacing some recent-league opponent seats with competitive older frozen populations improves generalisation, without reducing current-network learning seats. This is a hypothesis, not a known improvement.

**Why now.** After the scenario-start run, the ordinary control beat its own start (v15105) by 5 points, but was only level with v9000 (`docs/SCENARIO-START-FINDINGS.md`). That fits progress which doesn't transfer across populations. It's one seed, so it's a lead.

**Earlier evidence.** A `fixed=none,1500+4295+9000` experiment was proposed in the past, but no result is recorded in the repository. The run script lists any earlier `experiment: fixed…` jobs and their benchmarks from the database in `curriculum-earlier.txt`, for reference.

## Arms
| | A: control | B: curriculum |
|---|---|---|
| Start | v16703 (the scenario experiment's ordinary control, pinned) | identical |
| Games | 50,000 | 50,000 |
| Batch, PPO, LR, temperature, hints, critic, reward, rules | production | identical |
| Current-network seats | ~80% (once the league has a snapshot) | the same seats, game by game |
| Past-opponent seats (~20%) | recent league snapshots | half recent, half fixed: v9000 and v11073, uniformly |
| Starts | ordinary | ordinary |

The expected mix in B is 80% current, 10% recent, 5% v9000 and 5% v11073. That is an experimental default, not a known optimum.

## What the tooling does, and what changed
**Existing `fixed=` arms.** A seat is a past opponent with probability 0.2. It then goes to a fixed lineup with probability `FixedShare` (default 0.5); otherwise it goes to a recent snapshot. Fixed seats never train: their samplers don't record. They map to the same agent identities, so agent-3's fixed seat plays v9000's agent-3.

**Two side effects of the existing rule:**
- The fixed-or-recent choice consumed draws from the same random stream as the current-or-past choice. So the two arms didn't put current networks in the same seats.
- Before the league's first snapshot (the first 320 games), fixed lineups took past seats that the control gave to current networks.

**The minimal extension: `PairedFixed`.** It is used only by `-experiment fixed=…`; ordinary jobs with `league_fixed` behave as before. With it:
- the current-or-past draw is exactly the control's;
- fixed lineups replace only recent snapshots, once the league has one;
- the fixed-or-recent choice has a random stream of its own.

Tests check that:
- the control schedule equals production's;
- current seats are identical between arms;
- the mix is 80/10/5/5;
- fixed weights don't change in training.

**Same start, checked.** Each arm restores v16703 (Adam moments reset, empty league, fresh reputations). It must match the start's weights hash (`Lineup.WeightsHash`) before training, so neither arm can start from whatever the previous arm left as the latest.

## Measurement
**Per arm:**
- training wall time, games, updates, on-policy decisions and game hours;
- seat-games by kind (current, recent, each fixed version) and current seats per agent;
- the training health signals the updates already log (explained variance, advantage SD, KL, clip fraction, gradient norm, value loss), as means over the run and over its last 100 updates;
- the start's and end's network hashes.

**Benchmarks.** 500 pairs per matchup (the scenario experiment's budget), greedy, seat-swapped, map-paired 95% intervals. Each arm plays:

| Opponent | Role |
|---|---|
| v16703 | common start |
| v15105, v13229 | **held out**: not fixed opponents of either arm. Each is reported separately, plus an equal-weight mean |
| v9000, v11073 | fixed archive: specialisation, secondary, not transfer |

The arms also play each other at equal games and at equal wall time (snapshots every ~2%).

**Anchors are checked before training.** If one can't be loaded, the run stops before training; choose and record a replacement then, not after results.

**Predeclared screen (B vs A, equal games).**
- **Promote to an independent confirmation** only if all three hold:
  - B wins at least 52% of decided games;
  - the place difference is positive;
  - B does clearly worse than A against no held-out anchor. "Clearly worse" means the win-share difference has its whole approximate 95% interval below 0.
- **Confirmation** means one more training seed with the same configuration and budget, and fresh benchmark maps, before promotion.
- **Stop** if B fails the screen, and go to Experiment 2: a materially different critic.
- **Equal-time** results are supporting. Every negative matchup is reported. Intermediate checkpoints aren't cherry-picked.

## Running it
```bash
bash scripts/curriculum-exp.sh
```
The script:
1. builds from a fresh worktree of HEAD, with the commit embedded (`arena.BuildCommit`), so the report's `code_revision` isn't `unknown`;
2. records provenance and the exact command;
3. lists earlier fixed-opponent experiments;
4. runs a 500-game smoke test per arm. It stops unless every anchor loads, both arms update, the build has a revision, and the treatment played fixed-opponent seats;
5. runs 50,000 games per arm with the benchmarks;
6. pushes the outputs to `data/curriculum-exp`.

**Options:** `FROM`, `FIXED`, `HELD_OUT`, `GAMES` and `PAIRS` override the defaults.

**After the run.** The last arm's networks (B's) are left as the latest. Both ends are pinned, and `tideworker -rollback-to` returns to A's.

Results for v16703: `docs/CURRICULUM-FINDINGS.md` (stopped: below the screen).
