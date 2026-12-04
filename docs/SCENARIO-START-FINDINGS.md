# Scenario-start PPO experiment: findings (v15105, seed 1)

**Verdict: stop the treatment.** At equal games, the scenario-start arm won 49.1% [46.3, 51.9] of decided games against the control, with place reward −0.013 [−0.030, +0.003]. That is below the predeclared screen (≥ 52% and a positive place difference). At equal wall time it is 50.4% [47.6, 53.2], place −0.003 [−0.021, +0.015]. Neither is evidence of a gain; neither proves equivalence. Per the roadmap, the treatment stops here without a confirmation run, and the next distinct experiment starts.

## Provenance
| | |
|---|---|
| Data | branch `data/scenario-exp`: `scenario-exp.json` (full report), `scenario-smoke.json`, logs, `scenario-provenance.txt` |
| Code | `main` at `a01a8e4` (from the provenance file). The binary's own stamp reads `unknown`: building from a temporary worktree didn't embed VCS information, so the HEAD recorded by the script is the reference. Tracked files were clean. |
| Start | v15105, networks `bbb6ba105fea0e8a`, both arms reset to it (Adam moments reset, empty league, fresh reputations) |
| Budget | 50,000 games per arm, batch 32 (1,563 updates each), one training seed |
| Benchmarks | 500 pairs (1,000 games) per matchup, greedy, seat-swapped, map-paired 95% intervals |

The provenance file also settles the earlier `+dirty` question: the working tree held untracked data files (pilot and puzzle JSONL) and an `unsloth_compiled_cache/` directory, which Go counts as modifications. No tracked file differed.

## Validity
- **Pool:** 1,000 source games, 3,000 positions (1,000 per third, quota met in every third), 0 rejected by the replay check, built in 35 s. Positions sit at 18%–82% of their game (10th–90th percentile), hours 30–138 (median 84). Mix: natural 100%.
- **Smoke run** (500 games per arm): both arms made 16 updates; the treatment played 44 scenario games; 0 restore failures; 0 pool rejections.
- **Full run:** the treatment played 4,989 scenario games (10.0%), spread over thirds 1,742 / 1,582 / 1,665, with 0 restore failures. No arm failed and the guard didn't trigger.

## Experience and cost
| | Control | Treatment | Treatment vs control |
|---|---|---|---|
| Training wall time | 0.63 h (79,630 games/h) | 0.65 h (76,953 games/h) | +3.5% time |
| Game hours learned from | 8.26 M | 7.88 M (+0.41 M replayed prefix) | −4.6% |
| On-policy tactics decisions | 61.7 M | 59.6 M | −3.5% |
| On-policy diplomacy decisions | 173.4 M | 165.6 M | −4.5% |
| Learning seat-games | 400,769 | 400,583 | same |

Equal games were close to equal experience here: scenario games are about half as long after the restart, but they are only a tenth of the games.

## Benchmarks
| Matchup | Win share | Place reward |
|---|---|---|
| Control end (v16703) vs start v15105 | **55.3% [52.6, 58.0]** | **+0.039 [+0.022, +0.055]** |
| Control end vs v9000 | 50.2% [47.5, 52.9] | +0.012 [−0.004, +0.028] |
| Treatment end (v18267) vs start v15105 | 51.4% [48.7, 54.1] | +0.002 [−0.015, +0.019] |
| Treatment end vs v9000 | 47.4% [44.8, 50.0] | +0.001 [−0.016, +0.018] |
| Treatment vs control, equal games | 49.1% [46.3, 51.9] | −0.013 [−0.030, +0.003] |
| Treatment vs control, equal wall time (0.63 h; treatment at 48,160 games) | 50.4% [47.6, 53.2] | −0.003 [−0.021, +0.015] |

Explanatory only (not objectives): ore was level in every matchup (126–128). The treatment broke more pacts: 3.15 per game against v15105's 2.73 and 3.18 against v9000's 2.82, while the control broke fewer than its opponents (2.46 against 2.61, 2.42 against 2.82). One possible cause is that scenario agents keep the source game's "undecided" persona hint; it's not established.

## Reading
- **The treatment shows no gain.** The point estimates favour the control slightly at equal games and are level at equal time. Under the rule, stop.
- **The control moved, which is worth noting.** 50,000 ordinary games from v15105 beat v15105 by 5 points (interval clear of 50%) but are only level with v9000. Ordinary training is still changing play measurably against its own start, without measurably beating an older version. That is consistent with progress that doesn't transfer across populations, the question Experiment 3 (opponent curriculum) asks. One seed and one benchmark per matchup, so it's a lead, not a finding.
- **Scope:** one training seed, 50,000 games, a 10% share and natural positions only, chosen with the selection rule in `docs/SCENARIO-START.md`. Other shares, longer runs or other position rules weren't tested, and this doesn't show scenario training can't help.

## State after the run
The experiment leaves the last arm's networks, the **treatment's v18267**, as the latest. Both end versions are pinned. If ordinary training should continue from the control instead:
```bash
go run ./cmd/tideworker -rollback-to 16703
```

## Next
Per the roadmap, one intervention at a time; no confirmation run for a treatment that missed the screen.
1. **Recommended: Experiment 3, opponent curriculum.** The control's result (beats its start, level with v9000) points at the opponent distribution. Compare production self-play with a league that keeps compatible frozen historical lineups (the existing `-experiment fixed=none,…` arms, e.g. `fixed=none,9000+11073`), with v9000 kept out of training when it is the held-out anchor, or a separate anchor used instead. Same budget, benchmark and screen. The existing tooling covers it; results from any earlier `fixed=` run would decide the exact arms.
2. **Experiment 2, a stronger value baseline**, needs a materially different critic: the critics already read an observation-only state summary (tactics revision 3). It is the fallback if Experiment 3 is neutral.
3. No reward, rule, feature, hint or PPO setting changes follow from this run.
