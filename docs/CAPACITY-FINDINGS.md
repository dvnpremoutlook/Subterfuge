# Actor-capacity experiment: findings (v20525, training seeds 21–23)

**Verdict: fail. Stop the widening and keep width 32, learning rate 0.003, the existing critic and v20525.**

Under the frozen three-seed screen (`docs/CAPACITY.md`), rules 1–4 fail and rule 5 passes. Every run completed.
- **Head to head:** the widened arm lost 48.8% to the control at equal games (place −0.019) and 48.4% at equal wall time (place −0.019). Only 1 of 3 seeds favoured it.
- **Held-out panel:** it was worse against all four anchors, each with a clearly negative place contrast in two seeds.

**The new units were not disconnected.** They learned, they grew, and they changed the policy measurably. The widened networks used their extra capacity, and play didn't improve.

Raw data: branch `data/capacity-exp` (`capacity-exp.json`, `capacity-exp.log.gz`, smoke run, provenance). Build `59b43dc`, 24 CPUs.

*Report wording:* the report's verdict line reads "retain the existing critic". That is a stale string: the fix naming the control was pushed after #34 merged. It is restored on this branch; the verdict itself is unaffected.

## Run
| | |
|---|---|
| Start | v20525 for every arm (weights hash checked), widened exactly for the treatment. The new units' hash is `443e635832a3529d`, the same in all three treatment arms. |
| Widths | Control: policy 32, critic 32. Treatment: policy 64, critic 32. Checked per arm. |
| Seeds | 21, 22, 23, paired. The preflight found no earlier job with these seeds. Current seat-games per arm were identical within each seed (400,709, 400,688 and 400,708). |
| Order | 21: control first. 22: treatment first. 23: control first. |
| Completed | 6 of 6 runs; no guard stop, no non-finite signal. |
| Benchmarks | head-to-heads 5,000 map pairs; start and anchors 1,000 each |
| Wall time | control 1.01, 1.09, 1.12 h; treatment 1.24, 1.26, 1.31 h. The widened arms took **+19%** wall time for 50,000 games. |
| After | production rolled back to v20525; every arm's end is pinned |

## Head to head (widened side)
| Seed | Equal games | Place | Equal wall time | Place |
|---|---|---|---|---|
| 21 | 49.0% [48.2, 49.8] | −0.024 | 47.3% (widened at 39,968 games) | −0.037 |
| 22 | 45.5% [44.6, 46.4] | −0.046 | 48.6% (widened at 43,040) | −0.023 |
| 23 | 51.9% [51.1, 52.7] | +0.013 | 49.4% (widened at 42,016) | +0.003 |
| **Mean** | **48.8%** (SD 3.2, range 45.5–51.9; t interval, df 2: 40.9–56.7) | **−0.019** (SD 0.030) | **48.4%** | **−0.019** |

## Screen (frozen rules)
| Rule | Result |
|---|---|
| 1. Mean equal-games share ≥ 52%, place > 0 | **fail** (48.8%, −0.019) |
| 2. 2 of 3 seeds favour on both share and place | **fail** (1 of 3: seed 23) |
| 3. Mean equal-time share > 50%, place > 0 | **fail** (48.4%, −0.019) |
| 4. Held-out panel: mean place ≥ −0.01, share ≥ −1 point | **fail** (place −0.017, share −1.2 points); **repeated clear harm against all four anchors** |
| 5. Every treatment and control run completed | pass |

## Held-out panel (widened − matched control: share points, place [95%])
| Anchor | Seed 21 | Seed 22 | Seed 23 |
|---|---|---|---|
| v15105 | −2.5, **−0.044 [−0.061, −0.026]** | −3.7, **−0.038 [−0.055, −0.020]** | +1.0, +0.015 [−0.003, +0.032] |
| v13229 | −2.1, **−0.032 [−0.050, −0.014]** | −3.7, **−0.039 [−0.057, −0.021]** | +1.0, +0.017 [−0.000, +0.035] |
| v9000 | −0.1, **−0.022 [−0.040, −0.004]** | −2.6, **−0.052 [−0.070, −0.035]** | −0.1, +0.018 [−0.001, +0.036] |
| v11073 | −1.5, **−0.024 [−0.042, −0.006]** | −1.5, **−0.023 [−0.041, −0.005]** | +1.2, **+0.020 [+0.002, +0.039]** |
| Mean | −1.5, −0.030 | −2.9, −0.038 | +0.8, +0.017 |

## Champion comparison (each arm vs v20525, 1,000 pairs)
| Seed | Width 32 | Width 64 |
|---|---|---|
| 21 | 48% [46, 50], place −0.02 [−0.03, −0.01] | 49% [47, 51], place −0.03 [−0.04, −0.02] |
| 22 | 48% [46, 50], place −0.01 [−0.02, +0.00] | 44% [43, 46], place −0.05 [−0.06, −0.03] |
| 23 | 48% [47, 50], place −0.01 [−0.03, −0.00] | 51% [49, 53], place +0.01 [−0.01, +0.02] |

**No candidate clears the champion gate.** Widened seed 23 is the only arm above v20525, and both its intervals include 50% and 0. It was picked from a failed treatment after looking at six screening benchmarks, so it isn't a promotion candidate. v20525 stays.

## Telemetry (widened arms; run mean → last 100 updates)
| | Tactics | Diplomacy |
|---|---|---|
| New output-weight norm | 0.92–0.99 → 1.09–1.18 | 1.26–1.38 → 1.71–1.75 |
| RMS of contribution to score, old units / new units | 6.4–6.6 / 0.46–0.48 → 0.52–0.68 | 2.5–2.6 / 0.68–0.78 → 0.85–1.16 |
| Correlation, old vs new contribution | −0.04 to 0.00 | 0.02 to 0.17 (late −0.05 to 0.36) |
| Ablation KL (policy vs policy without new units) | 0.010–0.013 → 0.013–0.015 | 0.022–0.048 → 0.014–0.062 |
| New-unit saturation (\|tanh\| > 0.95) | 0.20–0.21 → 0.47–0.49 | 0.73–0.74 → 0.91–0.93 |
| Update norm, old / new units | 0.18–0.19 / 0.19–0.20 | 0.077–0.079 / 0.13–0.14 |
| KL per update (control) | 0.0011–0.0012 (0.0008–0.0009) | 0.0007–0.0008 (0.0004–0.0005) |
| Clip fraction (control) | 0.34–0.36% (0.22–0.24%) | 0.05–0.07% (0.03–0.04%) |

Advantage SD, entropy and critic explained variance matched the controls (0.42–0.44).

**What the telemetry shows:**
- **The new units were active.**
  - Removing them changes the policy by a mean KL of 0.01–0.06 per decision, more than ten times a whole update's KL.
  - By the late per-head ablation, the largest effects are in the escort head (up to 0.16), the stance head (up to 0.08) and partner (up to 0.06).
  - Their contributions are mostly uncorrelated with the old units', so they added new directions rather than duplicating old ones.
- **Training moved faster with them, not better.** Per-update KL was about 40% higher and the clip fraction about 50% higher, at the same learning rate. The extra parameters gave PPO more room to move, and on held-out anchors that movement was mostly harmful.
- **The new diplomacy units saturated** (91–93% of activations late). Diplomacy's inputs include many binary and one-hot features, and the new units' fan-in weights grew to push them into the flat part of tanh. They still contributed (diplomacy ablation KL 0.014–0.062). This is recorded as an observation about this widening, not tuned after the fact.

## What this says
1. **This widening under this budget doesn't help, and it tends to hurt generalisation.** The new capacity was used, so the failure isn't disconnected units. It doesn't establish that the actor is never capacity-limited. It shows that adding 32 freely trained units to each head, at production PPO settings from v20525, makes the population worse against older lineages in two of three seeds.
2. **Seed variation was large again.** The SD of the equal-games share was 3.2 points (seed 23 +1.9 points, seed 22 −4.5). A single seed would have given either conclusion. The three-seed screen did its job.
3. **The plateau holds.** There have now been eight production-configuration 50,000-game runs from v20525: learning-rate ×1 seeds 1 and 2, critic bases 11–13 and width-32 controls 21–23. Every one ended level with v20525 or below on place (−0.001 to −0.06), while beating older anchors on average (held-out place +0.02 to +0.03 for this experiment's controls). Learning rate, curriculum, critic and actor width have each been tested and none moved it.

## Next step
Per the predeclared plan: stop the widening and return to width 32. There will be no 128 or 256 and no other widths, no tuning of the new units, and no diagnostic PR.

The next training experiment should be a materially different learning approach, designed and approved separately. **The proposal is cross-agent experience sharing:**
- **Why.** Each of the 10 agents learns only from its own seat, about 40,000 seat-games per 50,000-game run. Their decision heads and features are identical.
- **What.** Pool what the agents learn while keeping their play distinct. For example, a shared policy update across agents with agent identity, or independent per-agent adapters on a shared representation, using the correct behaviour-policy probabilities for every decision.
- **The start must be function-preserving from v20525,** as here, and screened on three paired seeds under the same frozen rule.

This is a proposal only. Its design, including how per-agent diversity is preserved and how off-agent data is weighted, needs its own write-up and approval before any code.
