# Learning-rate experiment: findings (v20525, training seed 1)

**Verdict: the screen passed; confirm before promoting.** At equal games, 2× the production learning rate (0.006 against 0.003) won 53.0% [51.0, 54.9] of decided games against the control. Its place difference was +0.007 [−0.006, +0.019]: positive, but with an interval that includes 0. At equal wall time it won 53.4% [51.5, 55.3], place +0.017 [+0.004, +0.030]. No held-out anchor shows clear harm.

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
