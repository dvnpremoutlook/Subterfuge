# Learning-rate experiment (Experiment 4)

**Hypothesis.** Twice the production learning rate gives more full-game improvement per game and per wall-clock hour, without destructive drift.

**Why.** Per-update KL is about 0.001 (tactics) and 0.0005 (diplomacy), and 0.2% / 0.04% of steps are clipped. Ordinary training still gains slowly: v15105 → v16703 → v20525 (`docs/CURRICULUM-FINDINGS.md`). Small KL isn't a defect on its own; this tests step size, it doesn't assume it.

## Arms
| | A: control | B: treatment |
|---|---|---|
| Start | v20525 (pinned; `-exp-from`, no rollback needed) | identical, checked by weights hash |
| Learning rate | production, 0.003 | 0.006 (×2) |
| Games | 50,000 | 50,000 |
| Batch 32, 3 PPO epochs, clip 0.2, gradient-norm clip 1, entropy bonus 0.01 below a 0.6 floor | production | identical |
| League (80% current, 20% recent snapshots), no fixed opponents, ordinary starts | production | identical, same seats game by game |
| Reward, rules, features, hints, temperature, networks | production | identical |

**What the multiplier changes.** Each agent has two trainers, tactics and diplomacy, and each runs one Adam optimizer over all its parameters: policy heads and value heads together, with no separate critic rate. So ×2 scales the whole step size of every trainer, actor and critic alike. It is one scalar intervention, not a test of which part matters.

**Recorded per arm.** The effective settings of each family (learning rate, epochs, clip, entropy, floor, gradient clip) go in the report (`learner`). They must be equal across agents, or the run stops. The rate goes back to the base after each arm.

**Reset state.** Each arm restores v20525 with Adam moments reset, an empty league and fresh reputations. These are the same restart semantics for both arms; no momentum carries over on either side.

**Seats.** Both arms use the production schedule: game *i* has the same current and past seats in both arms. Decisions and game lengths diverge as the policies do, and are recorded.

## Measurement
**Per arm:** training wall time (benchmarks excluded), games, updates, decisions, seat-games by kind and per agent, and the training health signals: KL, clip fraction, explained variance, advantage SD, gradient norm and value loss, over the run and its last 100 updates. Any guard event is recorded as an outcome.

**Benchmarks.** 1,000 pairs per matchup, greedy, seat-swapped, map-paired 95% intervals, with seeds apart from training. Each arm plays:
- **v20525 (common start).**
- **v15105, v13229, v9000, v11073 (held-out anchors).** None of them is a training opponent in either arm. The league holds only snapshots from each arm's own run. They are earlier lineages of these networks, so they're not unseen policies.
- **The other arm, at equal games (primary).**
- **The other arm, at equal wall time.** This uses the last snapshot at or before the faster arm's training time, never the best one.

The report orients the screen to the treatment.

**Run the arms one after another** on an otherwise idle machine, so CPU contention doesn't distort the time comparison. The script does this.

## Screen (predeclared)
**Promote to confirmation** only if B wins at least 52% of decided games against A at equal games, with a positive place difference, and does clearly worse than A against no held-out anchor.

| Result | Action |
|---|---|
| Passes, healthy training | Confirm: an independent training seed from v20525, and 5,000 pairs on fresh seeds. Promote only after that, with comparable or better compute efficiency. |
| Small positive, below the screen | Don't promote; keep 0.003. |
| Worse or unstable | Reject ×2; keep 0.003. Consider ×1.5 only if the health signals show overshoot. |
| No benefit, stable | Stop; move to a materially different critic (proposed, not authorised here). |
| Win share and place disagree, or anchors degrade | Don't promote; report both. |

If ×2 succeeds, it isn't multiplied again automatically.

## Running it
```bash
bash scripts/lr-exp.sh
```
The script:
1. builds from a fresh worktree with the commit embedded, and records provenance (commit, Go version, CPUs, untracked-file count, exact command);
2. runs a 500-game smoke test per arm. It stops unless every anchor loads, both arms update, the build has a revision, and the report shows the control at 0.003 and the treatment at 0.006;
3. runs 50,000 games per arm and 1,000-pair benchmarks;
4. pushes the outputs to `data/lr-exp`.

**Prerequisites:** Postgres, and no other training worker or heavy load.

**Options:** `FROM`, `MULT`, `ANCHORS`, `GAMES`, `PAIRS` and `SEED` override the defaults. `SEED=2 PAIRS=5000` is the confirmation: an independent training seed and fresh benchmark seeds, with outputs on `data/lr-exp-seed2`. Don't pass `-lr` to the worker: the multiplier applies to the worker's base rate, and the smoke run checks it is 0.003.

**After the run.** The last arm's networks (B's) are left as the latest, and both ends are pinned. Production stays at the stronger verified ordinary checkpoint (`tideworker -rollback-to 20525`, or to A's end) until an improvement is confirmed.

Results (training seed 1): `docs/LEARNING-RATE-FINDINGS.md` (screen passed; confirmation pending).
