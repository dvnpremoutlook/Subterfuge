# Diagnosing the attack-learning plateau (phase 1, read-only)

**What this is.** Measurement tools for one question: is the attack head's hint (the hand-written choice, a "heuristic" input starting at weight 3) holding back what the networks learn, especially about the reserve attacks added in PR B? Nothing here changes training, rewards, rules or the networks.

The training experiment (phase 2: a persistent hint factor in training, two arms from v15105) is **not** in this PR. It needs the owner's approval after these results.

## 1. What's measured
### During training (`att_*` in every check)
These are measured on the learning seats' own attack decisions since the last check, at training temperature 1, as recorded for PPO. Checks themselves play greedy, so they aren't used. **Counts are decisions** (one pick among options), not options.

| Metric | Meaning |
|---|---|
| `att_decisions` | attack decisions per seat per game |
| `att_options` | options per decision ("launch nothing" included) |
| `att_hint_dec`, `att_p_hint`, `att_hint_taken` | share of decisions with a hinted option; mean probability on it; how often it was taken |
| `att_res_dec`, `att_p_res`, `att_res_taken` | share of decisions offering at least one reserve attack; total probability on those; how often one was taken |
| `att_res_rank` | rank of the most likely reserve attack among all options (1 = top) |
| `att_res_gap` | log-probability of the best reserve attack minus the best ordinary attack (−2.3 = 10× less likely) |
| `att_pkg_dec`, `att_p_pkg`, `att_pkg_taken` | the same for specialist packages |
| `att_p_noop`, `att_noop_taken` | launching nothing |
| `att_p_res_early/mid/late` | probability on reserve attacks, by thirds of the game |

**Overhead:** under 1% per attack decision (measured: 6.19 vs 6.16 µs).

**Note on PR B's `res_taken`:** that metric counts reserve options per *offer* across every pick, so it is not comparable with `att_res_taken`, which is per decision.

### Without training
`tideworker -attack-diag N` plays N games with the chosen networks in every seat, at training temperature, learning nothing, and prints the `att_*` metrics. The seed is fixed, so runs repeat exactly.

### The hint factor
A factor alpha multiplies the attack head's hint input before the network scores the options:
- it reaches both the linear and the nonlinear parts of the score;
- other heads, and other features of the attack head, are untouched;
- alpha = 1 plays exactly as before (tested).

It's available in three places:
- `tideworker -attack-diag N -attack-diag-hint A`
- `tideworker -bench X:Y -bench-attack-hint-a A` (or `-b`), for full-game strength with one side scaled
- `tidepuzzle evaluate -attack-hint A`

This is a diagnostic intervention on frozen networks. A network trained with the hint at full strength may play badly without it, and that alone says nothing about training with a weaker hint.

### Puzzles
- `evaluate` now records each offered option's probability (temperature 1, even when playing greedy). For each puzzle it also keeps the probability mass at the first decision that offers a target: on options that win, on any option at the target, on the hint's option, on reserve attacks, and, for restraint puzzles, on attacking the hopeless target.
- **Denominators** are printed under the table:
  - **feas:** capture puzzles some plan wins in the engine;
  - **solved:** those captured by any means, including targets never offered (taken by ships already under way, or by a later pick);
  - **solv|rch:** solves among puzzles where a winning option was offered, judged by the static fight. This is why "20 solved" and "10 of 121" differ.

## 2. Suggested runs (v15105)
1. **Phase 0, settle reserve attacks** (about 2 minutes):
   ```bash
   go run ./cmd/tideworker -bench latest:latest -bench-no-reserve-b -bench-pairs 5000
   ```
2. **How the frozen networks choose, at each alpha:**
   ```bash
   for a in 1 0.75 0.5 0.25 0; do go run ./cmd/tideworker -attack-diag 400 -attack-diag-hint $a; done
   ```
3. **Puzzles at each alpha:**
   ```bash
   for a in 1 0.75 0.5 0.25 0; do go run ./cmd/tidepuzzle evaluate -input natural.jsonl -checkpoint latest -attack-hint $a -out sweep-$a.json; done
   ```
   Use the dev split for design decisions (`"split": "dev"` in each result). The test split stays untouched until a planned evaluation.
4. **Strength at a few factors** (side B scaled):
   ```bash
   for a in 0.75 0.5; do go run ./cmd/tideworker -bench latest:latest -bench-attack-hint-b $a -bench-pairs 1000; done
   ```

## 3. How to read it
| Observation | Reading |
|---|---|
| Lower alpha raises `p_good` (mass on winning options) more than `p_target` and `p_res` overall | The hint hides choices the network rates well: phase 2 is worth running |
| Lower alpha raises reserve and target mass across the board, `p_good` no more than the rest | Indiscriminate: weaker hints would add noise, not skill |
| Lower alpha barely moves reserve mass, and `att_res_gap` stays very negative | The hint isn't what holds reserve attacks back; the learned weights are. Look at features next |
| Strength falls steeply as alpha drops | The learned head relies on the hint as an input; a persistent change needs training to adapt (phase 2), not a switch |

Puzzle scores are secondary. The deciding measure stays full-game paired benchmarks.
