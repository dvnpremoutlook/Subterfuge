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

## 3. The head often holds when a capture is available
High hold rates alone don't show irrational restraint: the puzzle labels measure capture, not value (see the benchmark results below).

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

## Conclusion (before the benchmark; superseded below)
The evidence pointed to **learning, not information**, for *predicting a capture*:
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

## Probe-ranked attack benchmark (approved, diagnostic)
The question: does a better ranking of attacks place higher in ordinary games? The puzzles show a gap in ranking on sampled positions. They don't show that the gap limits full-game strength.

### Mode
`arena.Benchmark` plays **greedy** (`setGreedy`), with no reputations, in paired games that swap seats on one map. That is unchanged. The intervention (`policy.AttackRanker`) is greedy-gated:
1. The network picks as usual, with production candidates, scores and tie-breaking.
2. If it holds, the hold stands. Hold is never replaced.
3. If it attacks, the attack launched is the frozen probe's top attack. Ties keep the network's order.
4. Escort, sizing and launch then run as in production.

The same code is a rank permutation when sampling: the attack at the baseline's rank in the network's order becomes the attack at that rank in the probe's order. That keeps every probability's mass and uses the same random draw. It is tested, but not used by the benchmark.

Different attacks change later states, so hold rates and attack counts over whole games are outcomes, not invariants.

### The frozen probe
`probes/attack-probe-v15105-natural-dev.json`, hash `072c1a78fe6a…`:
- **Fit:** pairwise linear, on mechanics features (no hint or rank), on 184 mixed decisions from 29 lineages of the natural dev split, pipeline label.
- **Settings:** seed 1, 300 Adam steps, L2 1e-3.
- **Recorded:** standardisation, a split fingerprint, the source revision `84cf312`, the feature names and the tactics revision.
- **Fail-closed checks:** it is refused if edited (hash), built on other features, or malformed. At runtime it reads only the candidate features the policy built: no hidden state, no oracle.
- **Validation** (fit once on dev, scored once, not refit or tuned):

| Validation collection | Frozen probe | Network | Difference |
|---|---|---|---|
| Natural | 0.788 | 0.528 | +0.260 [+0.127, +0.354] |
| Enhanced | 0.723 | 0.554 | +0.169 [+0.060, +0.268] |
| Extreme | 0.790 | 0.536 | +0.254 [+0.116, +0.355] |

**Read before running:**
- The largest weights are `trust` (+1.36), `travel_h/24` (−1.31), `pkg` (+1.30), `need/50` (+1.10) and `fear` (+0.95). The relationship features predict capture against idle opponents. In real games, attacking a player the agent trusts has diplomatic costs no puzzle label sees, so check side B's betrayals and pacts as well as its strength.
- The travel-only arm (C) is the clean control for the deadline concern: puzzle horizons are tied to travel time.
- Puzzles with different horizons from one position are grouped by lineage. The traces don't record the horizon, so there is no horizon-conditioned breakdown yet.

### Protocol and commands
- **Arms:**
  - A: v15105 unchanged;
  - B: the same networks with probe-ranked attacks;
  - C (optional, after B): ranked by travel only;
  - D (the hold gate): deferred.
- **Primary outcome:** B's win share of decided games. **Key secondary:** B's place reward minus A's. Both have intervals clustered by map pair.
- **Run size:** 5,000 pairs (10,000 games), seed 1, all reported.

```bash
go build -o /tmp/tideworker ./cmd/tideworker
```
```bash
/tmp/tideworker -bench 15105:15105 -bench-pairs 20 -bench-attack-rank-b policy -bench-out bench-noop-check.json
```
```bash
/tmp/tideworker -bench 15105:15105 -bench-pairs 20 -bench-attack-rank-b probe -bench-attack-probe probes/attack-probe-v15105-natural-dev.json -bench-out bench-probe-smoke.json
```
```bash
/tmp/tideworker -bench 15105:15105 -bench-pairs 5000 -bench-attack-rank-b probe -bench-attack-probe probes/attack-probe-v15105-natural-dev.json -bench-out bench-probe-5000.json
```
```bash
/tmp/tideworker -bench 15105:15105 -bench-pairs 5000 -bench-attack-rank-b travel -bench-out bench-travel-5000.json
```

What each run is for:
- **The no-op check** must show exactly 50%, a zero place difference, `changed 0` and `top agree` equal to `eligible`.
- **The smoke run** checks the instrumentation only: hold violations 0, missing probabilities 0, changes above 0. It isn't for judging strength.
- **The two 5,000-pair runs** are the B and C arms.

Each `-bench-out` file records:
- the code revision (with `+dirty` if the tree changed) and both sides' network hashes;
- the probe in full, the flags, the seed and the mode;
- the time and games per second;
- B's share and place difference with intervals;
- side attack stats (attacks, reserve, package, specialists launched per seat-game);
- betrayals, survival and ore;
- the re-ranking counts: decisions, first picks, hold kept, eligible, changed (first and later), top agreement, rank displacement, conditional entropy and top probability, hold violations, invalid scores, and 40 same-state samples.

### Decision rules (agreed before running)
A +2 point win share is the practical reference.

| Result | Next step |
|---|---|
| B up in wins and place, intervals positive | Propose (not start) a training change, after review |
| Small positive, interval includes 50% | Report; a cost-benefit decision |
| Tight interval near 50% | Deprioritise capture-ranking supervision; look at restraint or the critic |
| Wide interval | Inconclusive |
| B worse | Reject this ranking; inspect travel, defence, betrayals and timing |
| Wins and place disagree | Report both; inspect before any change |

No training, migration or reward change follows from any row.

## Benchmark results (v15105, 5,000 pairs each, seed 1)
**The setup:**
- built at `163b8da`, a clean tree;
- both sides played networks hash `bbb6ba105fea0e8a`;
- the probe hash is `072c1a78fe6a…`;
- greedy, pairs swap seats, intervals are clustered by pair;
- 5,000 of 5,000 pairs completed in each run.

**Checks:**
- **The no-op check** (policy order, 20 pairs) reproduced the baseline exactly: 50.0%, place difference 0, identical side stats, 0 of 6,448 changed, top agreement 100%.
- **The smoke run** had no hold violations and no missing probabilities.

| Arm (side B) | B win share | B − A place reward | Changed attacks (of eligible) | Hold violations |
|---|---|---|---|---|
| **B: probe ranking** | **30.7% [29.9, 31.6]** | **−0.252 [−0.258, −0.245]** | 72% | 0 |
| C: travel only | 40.4% [39.5, 41.2] | −0.133 [−0.138, −0.127] | 57% | 0 |

Behaviour per seat-game, side B against side A:

| | Player attacks | Dormant attacks | Reserve attacks | Ore at end | Betrayals |
|---|---|---|---|---|---|
| Probe | 19.2 vs 12.7 | 19.3 vs 20.1 | 7.3 vs 2.6 | 105.9 vs 128.7 | 3.33 vs 3.04 |
| Travel | 16.7 vs 12.2 | 19.0 vs 19.9 | 3.9 vs 2.3 | 117.1 vs 128.6 | 3.76 vs 2.84 |

### Decision: "B is worse"
Both rankings are clearly harmful. Both intervals sit far below 50%, and wins and place reward agree.

What changes when attacks are re-ranked:
- The network still decided when to attack, and held as often as before.
- It launches against other players about 50% more often: +6.5 player attacks per seat-game for the probe.
- Dormant attacks fall slightly.
- Reserve attacks nearly triple.
- It ends with less ore.
- It breaks more pacts.

The capture proxy favours short, winnable hits on other players. In full games those cost the reserve and invite retaliation, and they are worth less than the targets the network picks.

### What this changes
The earlier reading, that this was learning and not information, was correct only about *predicting a capture*. It doesn't follow that the attack head should rank by capture:
- Its weak capture concordance (0.62) looks like it reflects other values: economy, defence, diplomacy and timing. No puzzle label sees them.
- Overriding it with a capture ranker loses about 19 points of win share; travel alone loses about 10.

**Next steps:**
- **Reject** this intervention and any capture-ranking supervision: no auxiliary capture head, no distillation toward the probe.
- **Don't train toward puzzle capture labels.** Puzzle scores shouldn't guide the attack head's ranking.
- **Leave alone:**
  - the hold diagnostic (arm D);
  - restraint questions: the head's holding may also be value-driven, and the rank result is a warning against forcing more attacks;
  - the critic and credit assignment.

  These are separate questions, and nothing here supports changing them.
- **A natural follow-up (no approval assumed):** the puzzle labels ignore what an attack costs. A value-aware label — the place outcome of forcing each option at a check-in, played out over whole games against active opponents — would show whether the head's ranking is near what value dictates. It is expensive, and should be considered only if the attack head remains the suspect.

These results come from one checkpoint (v15105) against itself, greedy play, and a frozen probe that wasn't tuned on the benchmark.

## Closeout
- **Decision:** reject probe- and travel-ranked attacks, and any supervision toward the current capture labels.
- **Production stays as it is:** the attack policy, and PR B's reserve options.
- **This changes nothing else:** hold behaviour, the critic, features, hints, PPO, rewards and architecture are untouched.
- **The reserve result stands separately:** reserve attacks on vs off gave 52.4% [51.6, 53.1] (`docs/PUZZLE-PR-B-REPORT.md`). The ranking result doesn't touch it.
- **The gate is local.** The hold gate keeps the network's hold at every state it visits. It doesn't keep whole-game hold rates, attack counts or the states visited: those diverge once a different attack is launched, as the side stats show.
- **Provenance:**
  - the raw outputs are on branch `data/probe-bench`: `bench-noop-check.json`, `bench-probe-smoke.json`, `bench-probe-5000.json`, `bench-travel-5000.json`;
  - each records the code revision `163b8da`, both networks' hash `bbb6ba105fea0e8a`, seed 1, greedy mode, the exact flags, timing and the full probe;
  - the probe is `probes/attack-probe-v15105-natural-dev.json`, hash `072c1a78fe6a…`;
  - the traces and analysis are on `data/attack-features`.
- **The rankers stay opt-in.** They live behind `-bench-attack-rank-a/-b` and are nil in play and training. The no-op, hold-gate and rank-permutation tests stay.
- **Where puzzles still fit.** Natural, enhanced and extreme puzzles remain mechanics, legality, candidate-coverage and execution regression fixtures. They are not for choosing checkpoints: capture solve rate is not strength.
- **Open, not pursued here:**
  - a read-only continuation-value pilot (forcing options at real decision states and playing whole games against active frozen opponents), which needs separate approval;
  - other plateau hypotheses: opponent diversity, reproducible resume, PPO and critic diagnostics;
  - scenario-start PPO.
