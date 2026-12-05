# Opponent-curriculum experiment: findings (v16703, seed 1)

**Verdict: stop the treatment.** At equal games the curriculum arm (half of past-opponent seats from frozen v9000 and v11073) won 47.5% [44.9, 50.1] of decided games against the control, place −0.012 [−0.028, +0.005]. That is below the predeclared screen (≥ 52% and a positive place difference). Against the held-out anchors it averaged 49.5% [47.6, 51.5] where the control averaged 52.4% [50.5, 54.3]. Per the plan, this treatment stops without a confirmation run.

## Provenance
| | |
|---|---|
| Data | branch `data/curriculum-exp`: `curriculum-exp.json`, `curriculum-smoke.json`, logs, `curriculum-provenance.txt`, `curriculum-earlier.txt` |
| Code | `95389ce` (main after #30), embedded at build (`code_revision` "95389ce… (ldflags)"); no tracked changes |
| Start | v16703, networks `5efa91e58de3f318`; both arms checked to start from its weights (`89aeb8d224c38f9c`), Adam moments reset, empty league, fresh reputations |
| Command | `tideworker -experiment fixed=none,9000+11073 -exp-from 16703 -exp-games 50000 -bench-pairs 500 -exp-anchors 15105,13229,9000,11073` |
| Jobs | smoke 21–22, full run 23 (control) and 24 (treatment) |
| Benchmarks | 500 pairs (1,000 games) per matchup, greedy, seat-swapped, map-paired 95% intervals |

**Earlier attempts.** `curriculum-earlier.txt` lists jobs 18–20 from an earlier invocation of the same experiment: smoke runs 18–19 and a full-run control (job 20) paused at 20,000 games. They aren't part of these results. No other `fixed` experiment exists in the database, so there was no earlier result to reuse.

## Validity
- **Pairing worked exactly.** Both arms had 400,769 current-network seat-games, with identical counts per agent (40,061–40,095).
- **The treatment's mix was as specified:** current 80.2%, recent 10.0%, v9000 4.9%, v11073 4.9%. The control had current 80.2%, recent 19.8%.
- **Smoke run:** every anchor loaded and both arms made 16 updates. The treatment played 140 fixed-opponent seat-games.
- **Full run:** no arm failed.
- **Guard:** in the treatment, the guard's checks once looked worse than the start, but its paired benchmark (42%, up to 51%) found no clear decline, so the run carried on.

## Experience, cost and training health
| | Control | Curriculum |
|---|---|---|
| Training wall time | 0.76 h (65,975 games/h) | 0.71 h (70,128 games/h) |
| Updates | 1,563 | 1,563 |
| On-policy tactics / diplomacy decisions | 61.7 M / 174.8 M | 61.9 M / 174.6 M |
| Game hours learned from | 8.25 M | 8.25 M |
| Explained variance, tactics / diplomacy (run mean) | 0.420 / 0.427 | 0.424 / 0.428 |
| KL per update, tactics / diplomacy | 0.0009 / 0.0004 | 0.0009 / 0.0006 |
| Clip fraction, tactics / diplomacy | 0.24% / 0.04% | 0.24% / 0.04% |
| Advantage SD, tactics | 0.730 | 0.726 |

The health signals were essentially the same in both arms, and the same over the last 100 updates. Equal games here was equal experience.

## Benchmarks
| Opponent (role) | Control (v20525) | Curriculum (v22089) |
|---|---|---|
| v16703 (common start) | 51.5% [48.9, 54.1], place **+0.034 [+0.018, +0.050]** | 51.9% [49.2, 54.6], place +0.007 [−0.010, +0.025] |
| v15105 (held out) | **55.3% [52.5, 58.1]**, place **+0.033 [+0.016, +0.051]** | 51.7% [49.0, 54.4], place **+0.027 [+0.010, +0.045]** |
| v13229 (held out) | 49.5% [46.8, 52.2], place +0.011 [−0.007, +0.029] | 47.4% [44.7, 50.1], place **−0.020 [−0.038, −0.003]** |
| Held-out mean (2) | **52.4% [50.5, 54.3]**, place **+0.022 [+0.009, +0.035]** | 49.5% [47.6, 51.5], place +0.004 [−0.009, +0.016] |
| v9000 (fixed archive) | 50.7% [48.0, 53.4], place **+0.025 [+0.008, +0.042]** | 51.5% [48.9, 54.1], place +0.014 [−0.005, +0.032] |
| v11073 (fixed archive) | 50.8% [48.1, 53.5], place **+0.053 [+0.034, +0.071]** | 50.0% [47.2, 52.8], place **+0.037 [+0.020, +0.054]** |

**Head to head:**
- **Equal games:** control 52.5% [49.9, 55.1], place +0.012 [−0.005, +0.029].
- **Equal wall time:** the curriculum arm was faster. The control at 0.70 h (46,112 games) against the curriculum's end won 47.9% [45.2, 50.6], place −0.017 [−0.035, +0.001]. That is the curriculum 52.1% at equal time, interval including 50%. This is supporting only: it compares a control 8% short of its budget, and the screen is at equal games.

**Degradation check.** No held-out anchor met the predeclared "clearly worse than the control" rule. Against v13229, the curriculum's place difference was negative with its interval clear of 0, while the control's wasn't. That is reported here, not hidden.

**Pacts (explanatory only).** Both arms broke far more pacts than their opponents and than their start did in the last experiment:
- the control broke 5.2–5.3 per game, against its opponents' 2.4–4.5;
- the curriculum broke 4.6–4.9 per game.

For comparison, v16703 broke about 2.5 per game when it was the end of the previous experiment. Betrayal rose in both arms over 50,000 games. Since the reward is place only, that is a strategy the agents found, not something rewarded directly.

## Reading
- **The curriculum didn't help.** It missed the screen at equal games. It averaged no better than even against the held-out panel. It didn't even beat the fixed archive it trained against by more than the control did.
- **Ordinary training kept improving a little, and this time it transferred.** The control beat its start on place (+0.034) and v15105 (55.3%), and was positive on place against v9000 and v11073. Its held-out mean was 52.4% [50.5, 54.3]. The previous experiment's control showed the same pattern: v15105 → v16703 at +5 points. So 50,000-game steps of production PPO are still producing small, mostly transferable gains. The "plateau" is slow progress, not none.
- **The updates are small.** KL per update is about 0.001 (tactics) and 0.0005 (diplomacy), with 0.2% and 0.04% of steps clipped, and the same late in the run. The critics explain about 42% of outcome variance, stably. Together these fit "the value baseline works moderately; each update moves the policy very little". This is an observation, not a threshold verdict: small KL isn't a defect in itself.
- **Scope:** one training seed, 50,000 games, one archive (v9000 and v11073) at one share (50% of past seats). Other archives, shares or longer runs weren't tested.

## State after the run
The last arm's networks, the **curriculum's v22089**, are now the latest. Both ends are pinned. The control's v20525 is the stronger candidate to continue from:
```bash
go run ./cmd/tideworker -rollback-to 20525
```

## Next
The plan names **Experiment 2, a materially different critic**, as the next treatment after a failed curriculum. The health numbers above are relevant to that choice:
- **Critic (as planned).** With explained variance stable at about 0.42, a materially different baseline could still reduce gradient noise. That is the predeclared next step.
- **Step size (evidence-driven alternative).** Every update moves the policy by about 0.001 KL, consistently across both arms and both experiments' controls, and ordinary training is still gaining slowly. A controlled learning-rate (or epoch) experiment from v20525 would test that directly. It is one change, with the same budget and screen: e.g. LR ×2 against production.

Both are single, bounded, training experiments; the owner chooses which runs first. No reward, rule, feature, hint or opponent-mix change follows from this run.
