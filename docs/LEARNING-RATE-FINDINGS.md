# Learning-rate experiment: findings (v20525, training seeds 1 and 2)

## Final decision (after the confirmation)
**Not confirmed: keep 0.003.** On the independent training seed 2, 2× was clearly worse than 1×:
- **equal games:** 46.3% [45.5, 47.1], place −0.043 [−0.049, −0.038];
- **equal wall time:** 45.6%, place −0.085.

Every held-out anchor flagged clear harm against the control. Under the rule frozen before seed 2 (`docs/LEARNING-RATE.md`), rule 1 fails, so 0.003 stays the production rate. The next training experiment is the critic, with no further rate search on this data. Production stays at v20525: no candidate from either seed beat it. Seed 2 is in its own section below; the seed-1 report follows it unchanged.

## Seed 1 (screen)

**Verdict at the time: the screen passed; confirm before promoting.** At equal games, 2× the production learning rate (0.006 against 0.003) won 53.0% [51.0, 54.9] of decided games against the control. Its place difference was +0.007 [−0.006, +0.019]: positive, but with an interval that includes 0. At equal wall time it won 53.4% [51.5, 55.3], place +0.017 [+0.004, +0.030]. No held-out anchor shows clear harm.

Per the predeclared table, the next step is a confirmation: an independent training seed from v20525 and 5,000 pairs on fresh seeds. Nothing is promoted yet: the production rate stays 0.003 and the production checkpoint stays v20525.

**Caution: neither arm beat its start.**
- control: 47.5% [45.7, 49.4], place −0.020 [−0.032, −0.007];
- treatment: 48.3% [46.5, 50.1], place −0.010 [−0.023, +0.002].

The treatment beats the control, but this 50,000-game step doesn't beat v20525 at either rate.

## Provenance
| | |
|---|---|
| Data | branch `data/lr-exp`: `lr-exp.json`, `lr-smoke.json`, logs, `lr-provenance.txt` |
| Code | `4f739fc` (main after #31), embedded at build ("4f739fc… (ldflags)"); no tracked changes; 24 CPUs |
| Start | v20525, networks `60e0e4656cbfdcbd`; both arms checked to start from its weights (`84b5e09984ed7fb1`), Adam moments reset, empty league, fresh reputations |
| Command | `tideworker -experiment lr_multiplier=1,2 -exp-from 20525 -exp-anchors 15105,13229,9000,11073 -exp-games 50000 -bench-pairs 1000` |
| Jobs | 34 (×1) and 35 (×2), run one after the other |
| Effective settings | tactics and diplomacy: LR 0.003 (A) or 0.006 (B); entropy 0.01, floor 0.6, gradient clip 1, 3 epochs, PPO clip 0.2 in both |
| Benchmarks | 1,000 pairs (2,000 games) per matchup, greedy, seat-swapped, map-paired 95% intervals |

## Validity
- **Smoke run:** rates 0.003 and 0.006, 16 updates per arm, every anchor loaded.
- **Pairing:** both arms had 400,769 current seat-games with identical per-agent counts (40,061–40,095). The mix was current 80.2% and recent 19.8% in both.
- **Guard:** in both arms, the 24-game checks once looked worse than the start. The guard's paired benchmark (49%, up to 56%) found no clear decline, so both arms ran their full 50,000 games. These events are recorded here, not acted on.

## Experience, cost and training health
| | ×1 (A) | ×2 (B) |
|---|---|---|
| Training wall time | 0.78 h (64,090 games/h) | 0.79 h (63,533 games/h) |
| Updates | 1,563 | 1,563 |
| Tactics / diplomacy decisions | 61.0 M / 173.8 M | 61.7 M / 179.5 M |
| Mean game length | 164.3 h | 164.2 h |
| KL per update, tactics / diplomacy | 0.0009 / 0.0005 | **0.0018 / 0.0008** |
| Clip fraction, tactics / diplomacy | 0.24% / 0.03% | **0.74% / 0.11%** |
| Explained variance, tactics / diplomacy | 0.421 / 0.427 | 0.432 / 0.442 |
| Gradient norm, tactics / diplomacy | 0.175 / 0.290 | 0.204 / 0.332 |
| Value loss, tactics / diplomacy | 0.570 / 0.566 | 0.567 / 0.561 |

Doubling the rate roughly doubled the KL per update and tripled the clipping, and kept both steady through the last 100 updates. Explained variance was slightly higher and value loss slightly lower. There is no sign of overshoot or instability.

## Benchmarks
| Opponent | ×1 (v27839) | ×2 (v29403) |
|---|---|---|
| v20525 (common start) | 47.5% [45.7, 49.4], place **−0.020 [−0.032, −0.007]** | 48.3% [46.5, 50.1], place −0.010 [−0.023, +0.002] |
| v15105 | 51.4% [49.5, 53.4], place +0.011 [−0.001, +0.024] | **53.4% [51.5, 55.3]**, place **+0.033 [+0.021, +0.045]** |
| v13229 | **46.9% [45.0, 48.8]**, place **−0.022 [−0.034, −0.011]** | 48.5% [46.6, 50.4], place −0.005 [−0.017, +0.008] |
| v9000 | 51.8% [50.0, 53.7], place **+0.021 [+0.009, +0.033]** | 50.6% [48.7, 52.5], place **+0.020 [+0.008, +0.033]** |
| v11073 | 50.3% [48.4, 52.2], place **+0.041 [+0.029, +0.053]** | 50.0% [48.1, 52.0], place **+0.048 [+0.036, +0.061]** |
| Held-out mean (4) | 50.1% [49.2, 51.1], place **+0.013 [+0.007, +0.019]** | 50.6% [49.7, 51.6], place **+0.024 [+0.018, +0.030]** |

**Head to head (treatment's side):**
- **Equal games:** 53.0% [51.0, 54.9], place +0.007 [−0.006, +0.019].
- **Equal wall time:** 0.78 h; the control's end against the treatment at 49,184 games. 53.4% [51.5, 55.3], place +0.017 [+0.004, +0.030].

**Anchors.** The treatment did as well as or better than the control on every held-out anchor except v9000. There it was 1.2 points lower in win share, with the same place difference, which is well short of clear harm. Its largest gains were against v13229 and v15105, where the control did worst.

**Pacts (explanatory).** Both arms break about 4.6–5.0 pacts per game, a little below v20525's 4.8–5.2 when facing them. Ore was level.

## Reading
- **The step size matters a little, in the expected direction.** A larger step gives a modest, consistent edge over the production rate: in the head-to-head, at equal time, and on the held-out panel's place reward. Training stayed healthy.
- **Win share and place reward agree in sign but not in strength.** The win share interval clears 50%; the place interval at equal games includes 0. That fits a small effect seen first in who wins. Confirmation should settle it.
- **v20525 wasn't beaten by either arm.** v20525 was itself the stronger end of the last experiment, selected after the fact. Some regression to the mean is expected. But the control's clear loss to it (place −0.020) also says a 50,000-game step of production training isn't reliably an improvement. Progress across steps looks noisy and partly non-transitive: both arms still beat v15105, v9000 and v11073 on place.
- **Scope:** one training seed, one rate (×2), 50,000 games.

## State after the run
The last arm's networks, the **treatment's v29403**, are now the latest. Both ends are pinned. Production should stay at v20525 until an improvement over it is confirmed:
```bash
go run ./cmd/tideworker -rollback-to 20525
```

## Next: the predeclared confirmation
Same configuration and budget from v20525, with **training seed 2** (an independent game schedule) and **5,000 pairs** on fresh benchmark seeds:
```bash
SEED=2 PAIRS=5000 bash scripts/lr-exp.sh
```
`-exp-first-seed 2` changes both the training schedule (job seed 1,000,003·2) and the benchmark seeds. Outputs go to `data/lr-exp-seed2`.

| Confirmation result | Action |
|---|---|
| ×2 again beats ×1 (positive intervals) and doesn't trail it on anchors | Adopt 0.006 for future training, still from the best verified checkpoint |
| Not reproduced | Keep 0.003; move on to a materially different critic |

Since neither arm beat v20525 here, adopting the rate is a statement about training efficiency, not a new production checkpoint. A new checkpoint should beat v20525 in its own benchmark before it replaces it. No reward, rule, feature, hint or opponent-mix change follows from this run.


## Seed 2 (confirmation)
**Provenance.**
| | |
|---|---|
| Data | branch `data/lr-exp-seed2`: `lr-exp.json`, `lr-smoke.json`, logs, `lr-provenance.txt` |
| Code | `e9433e4` (main after #32), embedded at build; no tracked changes; 24 CPUs |
| Command | `tideworker -experiment lr_multiplier=1,2 -exp-from 20525 -exp-anchors 15105,13229,9000,11073 -exp-first-seed 2 -exp-games 50000 -bench-pairs 5000` |
| Start | v20525 (`60e0e4656cbfdcbd`); both arms checked to start from its weights (`84b5e09984ed7fb1`) |
| Jobs | 38 (×1, ended v31001) and 39 (×2, ended v32565), one after the other |
| Settings | as seed 1: rates 0.003 and 0.006; epochs, clips and entropy unchanged |
| Benchmarks | 5,000 pairs (10,000 games) per matchup, on seeds disjoint from seed 1's |

**Validity.**
- **Pairing:** both arms had 400,591 current seat-games with identical per-agent counts (40,038–40,076). The schedule differs from seed 1's, as intended.
- **Completion:** both arms completed 50,000 games and 1,563 updates.
- **Guard:** in the ×2 arm, the checks twice looked worse than the start. The guard's benchmarks (43%, up to 51%; then 50%, up to 57%) found no clear decline, so the arm wasn't stopped.

**Training health.**
| | ×1 | ×2 |
|---|---|---|
| Wall time | 0.81 h | 0.83 h |
| KL per update, tactics / diplomacy | 0.0009 / 0.0004 | 0.0019 / 0.0010 |
| Clip fraction, tactics / diplomacy | 0.24% / 0.03% | 0.75% / 0.15% |
| Explained variance, tactics / diplomacy | 0.430 / 0.437 | 0.424 / 0.434 |
| Same, last 100 updates | 0.442 / 0.453 | 0.428 / 0.439 |

These are the same step-size signature as seed 1, with no rise late in the run. Training was stable; it simply didn't produce a better policy this time.

**Benchmarks (5,000 pairs).**
| Opponent | ×1 (v31001) | ×2 (v32565) |
|---|---|---|
| v20525 (common start) | 49.9% [49.0, 50.7], place −0.001 [−0.007, +0.004] | **45.8% [45.0, 46.7], place −0.044 [−0.050, −0.039]** |
| v15105 | 53.9% [53.1, 54.7], place +0.030 [+0.024, +0.035] | 50.1% [49.3, 50.9], place −0.018 [−0.023, −0.012] |
| v13229 | 49.0% [48.2, 49.9], place −0.006 [−0.012, −0.000] | 45.1% [44.3, 46.0], place −0.049 [−0.055, −0.043] |
| v9000 | 51.2% [50.4, 52.1], place +0.032 [+0.027, +0.038] | 47.5% [46.6, 48.3], place −0.015 [−0.020, −0.009] |
| v11073 | 51.1% [50.3, 52.0], place +0.042 [+0.036, +0.047] | 47.5% [46.7, 48.4], place −0.001 [−0.007, +0.005] |
| Held-out mean (4) | 51.3% [50.9, 51.7], place +0.024 [+0.022, +0.027] | 47.6% [47.1, 48.0], place −0.021 [−0.023, −0.018] |

**Head to head, treatment's side.**
- **Equal games:** 46.3% [45.5, 47.1], place −0.043 [−0.049, −0.038].
- **Equal wall time:** the ×2 arm's snapshot at 48,160 games against the ×1 end. 45.6% [44.7, 46.4], place −0.085 [−0.091, −0.079].

**The frozen rule, item by item.**
1. ≥ 52% with place > 0 at equal games: **fails** (46.3%, −0.043).
2. No clear held-out harm: **fails**, clearly worse against all four anchors.
3. Stable training: holds.
4. Equal time in the same direction: **fails**.

The decision is "Rule 1 fails, or the treatment is clearly worse": keep 0.003, and move to the critic.

## Across seeds
| | Seed 1 | Seed 2 | Mean of the two |
|---|---|---|---|
| ×2 vs ×1, equal games, win share | 53.0% [51.0, 54.9] | 46.3% [45.5, 47.1] | 49.7% |
| ×2 vs ×1, equal games, place | +0.007 [−0.006, +0.019] | −0.043 [−0.049, −0.038] | −0.018 |
| ×1 end vs v20525, place | −0.020 | −0.001 | −0.010 |
| ×2 end vs v20525, place | −0.010 | −0.044 | −0.027 |
| ×1 held-out mean, place | +0.013 | +0.024 | +0.019 |
| ×2 held-out mean, place | +0.024 | −0.021 | +0.002 |

These are two independent training runs; their games aren't pooled. The across-seed mean favours ×1, and only ×1 stays positive on the held-out panel in both seeds.

## What this says about the experiments so far
- **Training-run variance is large, and benchmark intervals don't include it.** The same configuration, from the same start, gave the ×2 arm +0.024 held-out place on seed 1 and −0.021 on seed 2. Each was measured with tight intervals. A benchmark interval covers evaluation noise for *one* trained network. It says nothing about how a second training run of the same setting would come out. The seed-1 screen passed on what this shows was largely run-to-run luck.
- **Checkpoints move a lot within a run.** The ×2 arm at 48,160 games scored −0.085 place against the ×1 end. Its own end, 1,840 games later, scored −0.043.
- **The same caveat applies to the earlier single-seed verdicts.** The scenario-start and curriculum treatments were each stopped on one training seed, and so was this screen. Their point estimates (49.1% and 47.5%) are within the spread seen here between two seeds of one setting. Those stops stand under the predeclared rules, but they are weaker evidence than their intervals suggest.
- **Ordinary training at 0.003 looks consistent on the held-out panel:** held-out place +0.013 and +0.024 on the two seeds, and +0.022 in the curriculum experiment's control. But against its own start it is noise around zero: −0.020, then −0.001.

## Next
**The critic experiment (per the plan), with one change of method:** screen on **at least three training seeds per arm**. Each 50,000-game arm takes about 0.8 h here, so three seeds per arm is about 5 h of training.
- **Decide on the across-seed mean** of the equal-games comparison.
- **Count training seeds, not benchmark games,** as the unit of replication: report the seed-to-seed spread, and judge the effect against it.

The experiment runner already runs several seeds (`-exp-seeds 3`). What's missing is an across-seed summary and screen in the report. That would be a small addition to the critic PR, not a separate diagnostic step.

**Checkpoint:** production stays at **v20525**. No candidate beat it: the best was ×1 seed 2 at 49.9% [49.0, 50.7], place −0.001. The last arm's networks (×2 seed 2, v32565) are now the latest, so return to v20525 before any ordinary training:
```bash
go run ./cmd/tideworker -rollback-to 20525
```
