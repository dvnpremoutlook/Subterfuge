# Scenario-start PPO experiment (Experiment 1)

Does training on some games that start from real mid-game positions make stronger full-game agents? This is a bounded control/treatment training run. The treatment is a hypothesis, not a known improvement. Full-game strength is the outcome; puzzle scores are not used.

## Arms
| Setting | A: control | B: treatment |
|---|---|---|
| Start networks | v15105 (pinned) | identical |
| Ordinary self-play | 100% | about 90% |
| Scenario-start games | 0% | about 10% (a seeded draw per game) |
| Reward | finishing place, production table | identical |
| PPO, batch, temperature, hints, critic | production | identical |
| Opponent schedule | production (80% current, 20% league) | identical: game i gets the same seat kinds in both arms |
| Budget | 50,000 games | 50,000 games |

**Reset state, documented.** Both arms start from the same weights with Adam moments reset (`Trainer.Restore`), an empty league and fresh reputations. That is how every `-experiment` arm starts.

The control arm trains exactly as production does. A test checks this: with share 0, a pool and the stats change no weight.

## How a scenario game works
**The pool.** The pool is built once per experiment and shared by every arm and seed:
1. Play `-exp-scenario-sources` source games (default 1,000). These are ordinary self-play games of the start networks: all ten seats active, temperature 1, no reputations, deterministic per seed.
2. Every 6 game hours, a position is a candidate if:
   - the game is still on, with at least three seats alive;
   - some living seat holds a free specialist;
   - some ship is at sea toward a port another seat owns.

   Captures aren't required, and neither is a winnable attack. Holding, defending, moving or keeping specialists can be the better play there.
3. Keep up to one candidate per third of the game (between 10% and 90% of its length), drawn uniformly with a seeded draw. Positions in a third with no candidate are counted, not substituted.
4. Replay each source game independently. Every kept position must reproduce its state hash, or it is rejected and counted.

The pool records quotas, realised counts, missing thirds and rejections. The game length is used only to choose positions; nothing the policy sees depends on it.

**A scenario game.**
1. Replay the source game from the start to the scenario's hour, and check the state hash there.
2. Hand every seat to the networks the normal schedule gives it: current, league or fixed, chosen as in an ordinary game.
3. Reseed every sampler and the engine's random stream.
4. Play to the normal end.

Each agent is the same object throughout. Its memory, relations, pending orders and committed crew are as they were; only its networks change. This is the replay method of the continuation pilot (100/100 fidelity checks).

**What reaches PPO.** The source networks' samplers never record, so the replayed prefix isn't on-policy experience. Only decisions the current networks sample after the restart, at temperature 1 with their own probabilities, are learned from. They are judged by the ordinary finishing-place reward.

**Restore failure.** If a restore fails, the game is played as an ordinary game and counted. The smoke run requires 0.

**Differences from an ordinary game, stated plainly:**
- **Personas.** Agents keep the source game's persona hint, "undecided", since the source had no reputations. Their reputation source switches to the training one at the restart.
- **Reputations.** Scenario games don't feed the rolling reputations, because their records include the replayed prefix.

**Mix.** The roadmap's target was 60% natural, 30% enhanced and 10% extreme. Edited puzzle positions (enhanced, extreme) have no agent state that goes with them: no memory, relations or pending plans. So they can't be legitimate game starts, and they stay evaluation-only. The pool is **natural 100%**, recorded as `mix` in the report.

**Leakage.** Source games use a seed range of their own (`arena.ScenarioSeed`), apart from training and benchmark seeds. No puzzle collection, and so no locked test puzzle, is used.

## Measuring
**Accounting.** Each arm records:
- games and scenario games;
- restore failures;
- game hours played by the training networks, and prefix hours replayed;
- on-policy tactics and diplomacy decisions;
- learning seat-games and updates;
- wall time.

Scenario games are shorter after the restart, so equal games aren't equal experience. The replayed prefix also costs CPU, and that counts in wall time.

**Benchmarks.** These are paired, seat-swapped and map-clustered, with greedy inference and `-bench-pairs` pairs (500 for screening). Each arm plays:
- against the start (v15105) and the anchors (`-exp-anchors`, default 9000);
- head to head at equal games;
- head to head at equal wall time: each arm's networks at the faster arm's training time, from snapshots every ~2% of the run.

The primary outcomes are win share and place reward.

**Predeclared screen (equal games).**
- **Promote to confirmation** if the treatment wins at least 52% of decided games against the control, with a positive place difference. This is a screen, not proof.
- **Adopt** only after a confirmation on independent seeds: 5,000 pairs and at least one more training seed, positive intervals, and no material regression against anchors. Equal-time results are reported too.
- **Stop** if neutral or worse, and move on to the next distinct experiment.
- **No early stopping:** no repeated peeking, and no stopping on a favourable interval. A non-significant result is not equivalence.

The report writes the screen's verdict for each treatment arm. Equal-time results are marked "supporting".

## Running it
```bash
bash scripts/scenario-exp.sh
```
The script:
1. builds the worker from a fresh worktree of HEAD (so the revision isn't `+dirty`), and records `git status --porcelain --untracked-files=all` and the binary's VCS stamp in `scenario-provenance.txt`;
2. runs a smoke test of 500 games per arm. It stops unless both arms made updates, the treatment played scenario games, and no restore or pool replay failed;
3. runs 50,000 games per arm and the benchmarks;
4. pushes the outputs to the `data/scenario-exp` branch.

**Prerequisites:** Postgres (`$TIDE_DB`), and no other training worker running.

**Options:** `FROM`, `ANCHORS`, `GAMES`, `PAIRS` and `SOURCES` override the defaults.

**After the run.** Every arm is a normal training job, and its end networks are pinned. The last arm's networks are left as the latest. `tideworker -rollback-to` returns to another.

## If it fails
**Restore fidelity.** If scenario starts can't be restored faithfully, the next experiment is the controlled critic-training one. The critics already read an observation-only state summary (tactics revision 3; see README), so that experiment would need a materially different baseline to be distinct.

**Neutral or worse.** Stop the treatment. Don't open a new chain of tactical diagnostics.

Results for v15105: `docs/SCENARIO-START-FINDINGS.md` (stopped: below the screen).
