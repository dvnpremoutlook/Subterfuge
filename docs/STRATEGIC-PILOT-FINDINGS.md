# Strategic continuation pilot: findings (v15105)

**Verdict: little uplift, reasonably tight intervals.** Forcing a different option at a single attack decision doesn't measurably improve the actor's finishing place under this continuation population. Per the predeclared table (`docs/STRATEGIC-PILOT.md`), attack ranking is deprioritised. Nothing was trained; Q estimates stay out of PPO.

## Provenance
| | |
|---|---|
| Data | branch `data/cv-pilot`: `cv-pilot.jsonl.gz`, `cv-pilot-analysis.json`/`.txt`, plus the 10-state smoke run |
| Networks | v15105, fingerprint `bbb6ba105fea0e8a`, in all ten seats, temperature 1, no reputations |
| Code | `0f1a1d0+dirty` (see caveats), MaxHours 504 |
| Design | 100 states, one per source game; up to 6 candidates; 16 replicates (0–7 discovery, 8–15 confirmation); source-game bootstrap |

## Validity checks
- **Replay fidelity:** 100 of 100 states passed the no-op check (end hash and reward reproduced).
- **Continuations:** 8,624 played, 0 invalid (no stale fingerprints or unreached decisions), 0 refused launches. 7,024 forced attacks launched; 1,600 were holds.
- **Distinct trajectories:** 8,444. 180 duplicates sit in 12 state-option cells where the forced option didn't change the game's course enough for the reseeded streams to diverge; they are kept as played.
- **Cost:** 0.49 CPU-seconds per continuation.

## Results (reward = production place table; win = finishing first)
**Primary, held-out (confirmation replicates only), all 100 states:**

| Measure | Mean uplift of the discovery-selected alternative | 95% interval |
|---|---|---|
| Place reward | −0.003 | [−0.034, +0.032] |
| Win share | −0.006 | [−0.034, +0.020] |

**By stratum (25 states each, reward):**

| Stratum | Uplift | 95% interval |
|---|---|---|
| Baseline hold | −0.011 | [−0.065, +0.049] |
| Baseline attack | −0.041 | [−0.110, +0.024] (win −0.045 [−0.095, −0.005]) |
| Package offered | +0.049 | [−0.019, +0.129] |
| Reserve offered | −0.008 | [−0.048, +0.033] |

**Prespecified comparisons (all 16 replicates, no selection):**

| Comparison | n | Reward difference | 95% interval |
|---|---|---|---|
| Hold instead of the network's attack | 47 | −0.014 | [−0.060, +0.034] |
| Attack (most likely) instead of the network's hold | 53 | +0.000 | [−0.018, +0.020] |

**Exploratory: best alternative on discovery, scored on discovery:** +0.093 [+0.067, +0.121]. This vanishes on held-out replicates, so it is winner's curse: with ~0.25 reward SD per state-option and 8 replicates, the maximum of up to 5 noisy alternatives looks good by chance.

**Per state:** 6% of states have a clearly positive held-out difference and 1% clearly negative, about what noise would give across 100 states.

## Reading
- **Matches "little uplift, tight intervals".** The all-states interval excludes any effect beyond ±0.035 reward. For scale, the rejected probe ranker cost −0.252 and the travel ranker −0.133 in full benchmarks; a single-decision effect of that order would be visible here.
- **Not "concentrated in hold decisions".** Neither direction of hold/attack helps: holding instead of attacking is −0.014, attacking instead of holding is 0.000. This agrees with the earlier finding that holding isn't the lever.
- **Package is the one positive point estimate**, +0.049, with an interval crossing 0. It is one of four strata, so it is a hint, not a finding. Does not trigger "targeted scenario-start PPO" on its own.
- **The attack stratum leans negative** (win −0.045, interval just clear of 0). Read with the same multiplicity caution: the network's attack choices, where it attacks, are at least not worse than the alternatives offered.
- **Timing doesn't change it.** By fraction of game elapsed at the decision (game length averages 167 h): first third −0.041 (n=29), middle +0.038 (25), last third 0.000 (46). None stands out given the noise.

## Caveats
- **Population:** conclusions hold for v15105 self-play at temperature 1. Greedy play, other checkpoints or mixed opponents could differ.
- **One decision, limited candidates:** each branch forces one decision once; 263 of 802 offered options weren't played. Value from multi-decision plans, or from options outside the six, isn't measured.
- **Sampling skew:** 51 of 100 selections fell back to another phase or any decision, because the stratum and phase together often had no decision. Chosen phase labels: 85 early, 15 mid, 0 late. By fraction of the actual game, though, decisions are spread out (median 0.60, 25% 0.20, 75% 0.82), since games are shorter than the phase bands assume. Late-game decisions in long games are under-covered.
- **Strata aren't pure:** baseline hold within the package stratum was 10 hold / 15 attack, within reserve 18 / 7. Picks: 58 first of a check-in, 42 later.
- **Noise:** per-replicate paired-difference SD 0.378; per state-option reward SD median 0.252. More replicates would tighten per-state estimates but not change the population mean much.
- **Dirty build:** the revision reads `+dirty`. `scripts/cv-pilot.sh` checks tracked files only, so this is most likely untracked files in the working tree. The networks fingerprint matches, every replay check passed, and the code is the merged `0f1a1d0`, so this doesn't change the reading; future runs should build from a fully clean tree.

## Recommendation
1. **Deprioritise attack ranking** (labels, probes, rankers, single-decision Q). Three independent tests now agree: capture-label ranking hurt, travel ranking hurt, and forced alternatives don't help.
2. **Next, look at the other plateau hypotheses**, still diagnostic only: training dynamics (advantage scale, critic explained variance per head, entropy over time), opponent diversity (how results change against older checkpoints), and critic quality at attack decisions.
3. **No training, reward, feature, hint or rule change** follows from this pilot. The package hint could be rechecked only as part of a separate, approved, predeclared run.
