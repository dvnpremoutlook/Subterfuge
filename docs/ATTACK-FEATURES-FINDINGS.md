# Attack feature diagnostics: findings (v15105)

**Data:**
- checkpoint `latest` (v15105), greedy, tactics revision 4;
- natural (201 puzzles, 253 decisions), enhanced (425 puzzles, 544 decisions) and extreme (93 puzzles, 139 decisions), from the analysis output;
- **dev split only:** 350 test and 448 validation decisions were excluded and never read;
- folds and bootstrap are grouped by source game (lineage), with 1,000 resamples and seed 1;
- intervals are 95%;
- main label: **pipeline** (the real agent, forced to an option, finishing its check-in itself).

Engine and pipeline labels see the true state and play the other seats idle. They measure whether an option captures within the puzzle's horizon. They don't measure its value to the game's finishing place.

## 1. The information is in the features (no aliasing)
| Natural, pipeline | All features | Mechanics only |
|---|---|---|
| Known attack options | 1,551 | 1,551 |
| Conflicting vectors (a win and a lose, same features) | 38 | 36 |
| Of those, in the same decision | **0** | **0** |
| Near win-lose pairs (L∞ ≤ 0.02) | 0 | 0 |
| Wins sharing features with a lose | 12.4% | 12.4% |

Every conflict is across decisions. The examples checked are the same position mined twice for different targets and horizons. For example, `nat-1000016-0024-0-0-13` and `-23` share a state hash, with horizons of 35.9 h and 24.7 h. So the same option is labelled against two horizons: an artefact of the labels, not missing information.

Enhanced collisions are higher (27.5%). They are mostly between edit variants of one position (`…-e0` against `…-e1`). There an edit changed something the features don't show, such as defenders at a port the actor can't see. That is expected from the edits and isn't evidence about natural play.

## 2. Simple functions of the features rank winners much better than the network
Out-of-fold, grouped by lineage, on natural pipeline (184 mixed decisions, 29 lineages):

| Scorer | Concordance | Top-1 | Concordance minus network |
|---|---|---|---|
| Uniform | 0.500 | 0.541 (W/K) | |
| Hint | 0.485 [0.419, 0.546] | 0.504 | |
| **Network** | **0.618 [0.520, 0.702]** | 0.576 [0.379, 0.749] | |
| Linear, mechanics | 0.800 [0.726, 0.868] | 0.783 | **+0.182 [+0.088, +0.287]** |
| Linear + 32 tanh, mechanics | 0.810 [0.747, 0.876] | 0.804 | +0.192 [+0.098, +0.305] |

The other collections agree:

| Collection | Network | Linear, mechanics | Difference |
|---|---|---|---|
| Enhanced | 0.620 | 0.751 | +0.131 [+0.054, +0.224] |
| Extreme | 0.608 | 0.779 | +0.171 [+0.026, +0.280] |

The engine-no-escort and engine-best-escort labels give the same picture.

What the probes find:
- **A linear probe does as well as the nonlinear one.** Leaving out the hint and its rank changes nothing.
- **A single feature beats the network.** Shorter travel time alone gives a concordance of 0.712.
- **The strongest contrasts.** Between winners and losers within a decision:
  - `travel_h/24`: −0.19 [−0.29, −0.10], negative in 80% of decisions;
  - `rig`: +0.22, positive;
  - `reactor`: −0.23, negative;
  - `need/50`: +0.07, positive.
- **The network barely separates them.** Mean probability is 0.064 on winning options and 0.060 on losing ones.
- **The hint doesn't rank winners at all** (0.485).
- **Winning options are also cheaper.** They lose 0.16 specialists against 0.57 for losing options. So "captures" isn't buying the capture at a cost the label hides.

## 3. Holding is not rational restraint
Natural, pipeline:

| Category | n | P(hold) | Hold is argmax |
|---|---|---|---|
| All | 253 | 0.609 [0.543, 0.678] | 74.7% |
| Winnable (some option wins) | 237 | 0.603 [0.531, 0.685] | 73.4% |
| No known win | 11 | 0.765 | 100% |
| First pick | 201 | 0.561 | 72.1% |
| Later pick | 52 | 0.793 | 84.6% |

- **Holding barely depends on whether anything wins.** 237 of 253 decisions offer an option that captures, and the head still holds in 73% of them.
- **Hold usually outscores the best winning option.** It does in 77% of decisions, by a median of 2.0 logits.
- **Once the head attacks, its choice is near random.** It puts P(win | attack) at 0.673 against a uniform 0.644.
- **Later picks hold even more**, and in the extreme collection almost always (0.97).

## 4. The hint is not the limit (attack-diag, 400 frozen games)
| Metric | Hint ×1 | Hint ×0 |
|---|---|---|
| p(noop) | 0.461 | 0.466 |
| Entropy (H/log K) | 0.469 | 0.478 |
| p(reserve) | 0.128 | 0.147 |
| p(noop), hint says attack | 0.409 | 0.425 |
| p(noop), hint says hold | 0.813 | 0.734 |

Removing the hint changes almost nothing, as the phase 1 sweep showed. In full games the head holds 41% of the time where the hint attacks.

## Conclusion
The evidence points to **learning, not information**:
- the attack features already separate winning from losing options, linearly, with no aliasing within decisions;
- the network uses little of that, and keeps most of its mass on holding even when a capture is available.

This is a ranking and selection problem. Whether a better capture ranking would place higher in full games is **not** established. Captures within a puzzle horizon, against idle opponents, are a stand-in for value.

## Recommended next experiment: probe-ranked attacks in the benchmark (diagnostic, no training)
At benchmark time only, on side B, re-rank the attack options with the linear mechanics probe fit on dev puzzles. The rest stays as it is:
- the network's total attack and hold mass are unchanged;
- the attack mass is redistributed by the probe's softmax;
- nothing else changes: no weights, features, hints, rewards or training.

Run it as a paired, seat-swapped `latest:latest` benchmark, 5,000 pairs, finishing place as the measure.
- **If side B places better:** the capture ranking is worth learning. That justifies a training change, such as an auxiliary capture-prediction objective on the attack head, which needs your explicit approval as puzzle/supervised training.
- **If side B places no better:** capture ranking isn't what limits strength, and attack features are not the next lever.

A second arm (also moving hold mass toward attacks when the probe sees a win) would test restraint. It should come only after this one, so the two effects stay separate.

## Notes
- **`code_revision` reads "unknown".** `go run` doesn't stamp version-control info, so build with `go build` to get it.
- **The test split stays untouched.** The validation split is reserved for checking any probe or model chosen here.
