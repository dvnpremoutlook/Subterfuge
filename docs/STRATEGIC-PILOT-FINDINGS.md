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
- **Distinct trajectories:** 8,444. 180 duplicates sit in 12 state-option cells where the forced option didn't change the game's course enough for the reseeded streams to diverge. They stay in the primary analysis as sampled outcomes. Intervals resample source games, not continuations, so neither duplicates nor unique trajectories are treated as independent draws.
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
- **Matches "little uplift, tight intervals".** The all-states interval excludes a mean held-out uplift beyond about ±0.035 reward. The estimand is the value of a discovery-selected alternative at one sampled decision. It is not a bound on the best possible action, and it isn't comparable in size to the whole-game ranking benchmarks (probe −0.252, travel −0.133), which change every decision.
- **Not "concentrated in hold decisions".** Neither direction of hold/attack helps: holding instead of attacking is −0.014, attacking instead of holding is 0.000. This agrees with the earlier finding that holding isn't the lever.
- **Package is the one positive point estimate**, +0.049, with an interval crossing 0. It is one of four strata, so it is exploratory. It doesn't justify a new experiment on its own, and it must not be used to select checkpoints or authorise training.
- **The attack stratum leans negative** (win −0.045, interval just clear of 0). Read with the same multiplicity caution: the network's attack choices, where it attacks, are at least not worse than the alternatives offered.
- **Timing doesn't change it.** By fraction of game elapsed at the decision (game length averages 167 h): first third −0.041 (n=29), middle +0.038 (25), last third 0.000 (46). None stands out given the noise. This fraction uses the game's eventual length, so it is descriptive only and must never be an input to an observation-safe policy.

## Caveats
- **Scope:** v15105 in all ten seats (homogeneous, all active), temperature 1, no reputations, one forced decision, sampled options. Greedy play, other checkpoints or mixed opponents could differ. This doesn't show the policy is optimal.
- **One decision, limited candidates:** each branch forces one decision once; 263 of 802 offered options weren't played. A noisy discovery step can also miss good alternatives among those played. Multi-step improvements aren't excluded.
- **Sampling skew:** 51 of 100 selections fell back to another phase or any decision, because the stratum and phase together often had no decision. Chosen phase labels: 85 early, 15 mid, 0 late. By fraction of the actual game, though, decisions are spread out (median 0.60, 25% 0.20, 75% 0.82), since games are shorter than the phase bands assume. Late-game decisions in long games are under-covered. Future sampling should use phase bins observable before the decision, and report quotas against realised counts instead of silently substituting strata.
- **Strata aren't pure:** baseline hold within the package stratum was 10 hold / 15 attack, within reserve 18 / 7. Picks: 58 first of a check-in, 42 later.
- **Noise:** per-replicate paired-difference SD 0.378; per state-option reward SD median 0.252. More replicates would tighten per-state estimates but not change the population mean much.
- **Dirty build (unresolved provenance):** the revision reads `+dirty`. `scripts/cv-pilot.sh` checks tracked files only, so untracked files are a likely cause, but that isn't established. Passing replay checks show the runs were internally consistent, not that the build was clean. Future runs should record `git status --porcelain --untracked-files=all` and a hash of the relevant sources. If needed, a small clean smoke reproduction is enough; the full pilot shouldn't be rerun automatically.

## Recommendation
1. **Keep** the current attack ranking, reserve options (52.4% win share, an independent result), specialist handling and the tactical puzzle regression suite.
2. **Deprioritise sampled single-decision alternatives** and attack-ranking interventions. Capture-label ranking and travel ranking were rejected in whole-game benchmarks; forced alternatives here showed no held-out gain. Don't add capture supervision, reranking, hold overrides or continuation labels to PPO.
3. **Next, a separate diagnostic-only proposal on training health:** PPO correctness and telemetry, critic quality and gradient variance on held-out self-play, and the existing opponent-variety evidence before any new frozen cross-play.
4. **No training, reward, feature, hint or rule change** follows from this pilot.
