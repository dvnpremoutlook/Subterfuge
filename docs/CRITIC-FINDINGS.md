# Critic experiment: findings (v20525, training seeds 11–13)

**Verdict: fail. Keep the existing critic and learning rate 0.003. Production stays at v20525.**

Under the three-seed screen frozen in `docs/CRITIC.md`, rules 1, 2 and 5 fail:
- On the two seeds where both arms finished, the treatment is level with the control: a mean of 50.2% at equal games, place +0.002, and no seed favours it on both measures.
- The treatment's seed-13 run was stopped by the regression guard.

The screen's verdict doesn't depend on that stop: rules 1 and 2 fail on the completed seeds alone.

The telemetry shows why. The residual critic **didn't become a stronger critic**. It learned an output with an SD of about 0.035 (target SD ≈ 1). On each batch before learning from it, the combined estimate explained slightly *less* outcome variance than the existing heads alone: tactics 0.422 against 0.423 on seed 11. So the experiment never got to test "does a stronger baseline help PPO". It shows that this module, with these extra observation-only features, finds no predictable outcome variance that the existing critic misses.

Raw data: branch `data/critic-exp` (`critic-exp.json`, `critic-exp.log.gz`, smoke run and provenance). Build `4a66fc6`, 24 CPUs.

## Run
| | |
|---|---|
| Start | v20525 for every arm, weights hash checked. Pinned before the run, with v29403 and v32565. |
| Arms | `critic base` (existing) and `critic residual` (existing + residual state critic), 50,000 games each, learning rate 0.003, production PPO and league |
| Seeds | 11, 12, 13, paired (the same game schedule per seed) |
| Order | 11: base → residual. 12: residual → base. 13: base → residual. |
| Benchmarks | head-to-heads: 5,000 map pairs; start and anchors: 1,000 pairs each, the same maps for both arms of a seed |
| Completed | 5 of 6 runs. **Residual seed 13 was stopped by the guard** after 20,800 games (650 updates, 0.44 h): it won 33% against its start over three checks and 35% (at most 43%) in the 50-pair confirming benchmark. The guard restored update 350, and the arm was not benchmarked. |
| After the run | production rolled back to v20525 (by the script); every arm's end is pinned |

**The guard stop counts against the treatment**, as the frozen rule says. It was not a correctness or infrastructure failure, so there is no rerun.

Whether it was caused by the treatment can't be told from one stop:
- the residual barely changed the value estimates;
- the control arms had single guard checks as low as 29–33% too;
- this run had three low checks in a row (21%, 42%, 38%).

## Head to head (treatment's side)
| Seed | Equal games | Place | Equal wall time | Place |
|---|---|---|---|---|
| 11 | 49.5% [48.7, 50.4] | +0.008 | 50.1% | +0.019 |
| 12 | 50.9% [50.0, 51.7] | −0.004 | 53.0%* | +0.024 |
| 13 | stopped (guard) | | | |
| **Mean (2 seeds)** | **50.2%** (SD 0.9) | **+0.002** (SD 0.008) | 51.5% | +0.022 |

\*Seed 12 at equal wall time compares the residual arm at 47,136 games against the base arm's end (50,000 games), because the residual arm was slower. The residual arm's earlier snapshot beat the base arm by more (53.0%) than its own end did (50.9%). Snapshot-to-snapshot variation within one run is a few points, larger than any of these intervals.

## Screen (frozen rules)
| Rule | Result |
|---|---|
| 1. Mean equal-games share ≥ 52%, place > 0 | **fail** (50.2%, +0.002) |
| 2. 2 of 3 seeds favour on both share and place | **fail** (0 of 2: seed 11 has share < 50%, seed 12 has place < 0) |
| 3. Mean equal-time share > 50%, place > 0 | pass (51.5%, +0.022) |
| 4. Held-out panel: mean place ≥ −0.01, share ≥ −1 point | pass (place −0.002, share −0.1 points) |
| 5. Every treatment run completed | **fail** (seed 13 guard stop) |

No anchor showed repeated clear harm: no place contrast had its interval below 0 in two seeds.

## Held-out panel (treatment − matched control)
| Anchor | Seed 11: share, place [95%] | Seed 12: share, place [95%] |
|---|---|---|
| v15105 | −0.0 pts, +0.004 [−0.014, +0.021] | +3.7 pts, −0.001 [−0.018, +0.016] |
| v13229 | −0.7 pts, +0.012 [−0.006, +0.030] | +0.2 pts, −0.016 [−0.034, +0.002] |
| v9000 | −2.0 pts, +0.008 [−0.009, +0.026] | −0.5 pts, −0.012 [−0.030, +0.006] |
| v11073 | −2.4 pts, +0.002 [−0.016, +0.020] | +0.9 pts, −0.015 [−0.033, +0.003] |
| Equal-weight mean | −1.3 pts, +0.007 | +1.1 pts, −0.011 |

## Champion comparison (each arm vs v20525, 1,000 pairs)
| Seed | Base | Residual |
|---|---|---|
| 11 | 48% [46, 50], place −0.02 [−0.03, −0.01] | 48% [46, 50], place −0.01 [−0.02, +0.01] |
| 12 | 43% [41, 45], place −0.06 [−0.07, −0.05] | 47% [45, 49], place −0.06 [−0.07, −0.04] |
| 13 | 48% [47, 50], place −0.02 [−0.03, −0.01] | stopped |

**No candidate beats v20525.** Production stays there.

## Critic telemetry (during training, per batch before the critic learns from it)
| Arm | Tactics explained var: combined / existing heads only | Diplomacy explained var | Residual output SD (tactics, diplomacy) | Hours per 50,000 games |
|---|---|---|---|---|
| base 11 | 0.427 / 0.427 | 0.435 | – | 0.93 |
| residual 11 | 0.422 / 0.423 | 0.429 / 0.430 | 0.035, 0.027 | 1.02 |
| residual 12 | 0.427 / 0.429 | 0.436 / 0.436 | 0.036, 0.028 | 1.05 |
| base 12 | 0.427 / 0.427 | 0.435 | – | 1.00 |
| base 13 | 0.427 / 0.427 | 0.435 | – | 0.97 |
| residual 13 (stopped) | 0.431 / 0.433 | 0.439 / 0.441 | 0.035, 0.028 | (0.44 h for 20,800) |

- **The residual added nothing to prediction.**
  - In every arm, every family, and over the last 100 updates too, combined explained variance is equal to or slightly below the existing heads' own.
  - Per head, the residual arms match the base arms within ±0.01 (attack ≈ 0.37, escort ≈ 0.57, place ≈ 0.54).
  - Its gradient norm stayed small (≈ 0.06 tactics, ≈ 0.09 diplomacy).
  - So the 13 new features (ships and crew at sea, exposure, specialists in transit and captive, the projected ore race, committed launches, pact room), the pick index and sharing across heads carry no outcome information the existing critic lacks, at least none this module could learn at the production rate.
- **Everything else matched the control:** advantage SD (0.72–0.73), KL (≈ 0.0008 tactics, 0.0004 diplomacy), clip fraction (0.2%), policy gradient norm, entropy, value bias (+0.01). There were no non-finite signals in any run.
- **Overhead:** about 7% more wall time per game (1.03 h vs 0.97 h on average per 50,000 games).

## What this says
1. **This critic treatment didn't improve the baseline.**
   - The existing critic explains about 43% of outcome variance (z-scored finishing place).
   - A shared, wider module with more observation-only strategic features couldn't raise that.
   - That shows this implementation, these features and this budget didn't help. It doesn't show the remaining variance is irreducible, or that every stronger critic would fail. Much of it may come from later choices, other players, diplomacy and fog, but this experiment can't separate that from a critic this design couldn't find. A small residual isn't proof of a defect either: the unit tests show it learns a real signal when one exists.
   - This doesn't rule out a critic that sees something else entirely, such as other players' hidden state. That would break the observation-only rule, and nothing here suggests it.
2. **Ordinary training from v20525 doesn't improve on it.**
   - There have now been five production-configuration 50,000-game runs from v20525: the ×1 arms of learning-rate seeds 1 and 2, and the base arms of seeds 11–13.
   - Against v20525 their place differences are −0.020, −0.001, −0.02, −0.06 and −0.02. None beats it.
   - v20525 was itself chosen after the fact as the stronger end of an earlier run, so some regression to the mean is expected. Even so, a 50,000-game step of production training doesn't reliably improve this population. That is the plateau, and three single-factor training changes (learning rate, curriculum, critic) haven't moved it.
3. **Method.**
   - The two completed seeds agree with each other (SD 0.9 points), unlike the learning-rate seeds.
   - Still, within-run snapshot variation (seed 12, equal time) is larger than the benchmark intervals. Comparisons of single end checkpoints remain noisy at the ±2-point level, and screens should keep using several seeds.

## Next step
Following the predeclared plan: no retuning of this critic, and no diagnostic PRs. The next experiment is a controlled **PPO-epoch** or **capacity** experiment, each on paired multiple seeds.

**Recommendation: capacity, as a function-preserving widening of the policy heads.**
- Hidden width 32 → 64 for the tactics and diplomacy policy heads.
- The new hidden units have zero output weights, so the widened networks play exactly like v20525 at the start.
- Critic, learning rate, PPO, league and reward stay unchanged.
- Three paired seeds and the same frozen-screen structure as here.

**Why not epochs first.** PPO epochs (3 → 6) is mainly another way to take bigger optimisation steps per batch, and the learning-rate experiment already found ×2 step size unhelpful on its independent seed. The updates aren't constrained (KL ≈ 0.0008, 0.2% clipped), so more epochs would mostly repeat that test. Capacity tests something not yet tried: whether the policy can represent better play at all.

**Not proposed:** anything touching reward, rules, hints, opponents or the critic again. Promotion stays a separate gate: v20525 remains champion until a challenger beats it on fresh maps under the promotion rule.
