# Attack feature diagnostics (read-only)

Can the attack head tell winning options from losing ones, given what it sees? Phase 1 (`docs/ATTACK-DIAGNOSIS.md`) found it mostly holds, and that it barely separates winning from losing target options. This set of tools asks why:
- missing information (identical features, different outcomes);
- missed learning (the information is there, the network doesn't use it);
- sequencing (later picks differ from first picks);
- rational restraint (holding where nothing wins).

Nothing here changes policy, weights, features, hints, training, rewards or rules.

## Tools

### `tideworker -attack-diag N` writes a report
The report is `attack-diag-<networks>-x<factor>.json`, or the path given with `-attack-diag-out`. It contains:
- `schema_version` 1, the networks, the games, the seed and the seat-games denominator;
- `attack_hint`: present whenever `-attack-diag-hint` was given, 0 included, and absent when it wasn't;
- every `att_*` metric for all decisions, plus `att_first_*` (first pick of a check-in) and `att_later_*` (picks after a launch);
- the raw tallies.

Among the metrics:
- normalised entropy (H / log K);
- noop probability, separately where the hint holds and where it attacks;
- the hint option's probability, and how often it is taken;
- option mixes: crew, package and reserve.

### `tidepuzzle evaluate -trace FILE`
This writes JSONL: a header (schema, code revision, checkpoint, tactics revision, feature names, label definitions), then one line per attack decision of each puzzle. Every option carries:
- the features as built;
- the network's linear and hidden score parts, the score, its probability, and the hint's linear part;
- its class: hold, crew, package, reserve crew or reserve package;
- whether it was selected.

Labels, kept distinct:

| Label | What it is |
|---|---|
| `static_no_escort`, `static_best_escort` | The static fight on the actor's own observation (visible defenders at arrival). |
| `engine_no_escort` | The option played forward on a clone of the true state. Other seats idle, orders already given still execute. |
| `engine_best_escort` | Crew-only options with any multiset of the source's free combat specialists. An oracle upper bound: above 64 sets it is `unknown`. |
| `pipeline` | **The main label.** The real agent replays its earlier picks, is forced to this option, then decides the rest itself (greedy). |

Two rules apply to every label:
- **Attribution.** `win` means the target ends the actor's *and* it didn't when the actor launched nothing. If a target falls to the actor without any launch (a ship already under way), the engine and pipeline labels are `unknown`, so an option is never credited with an unrelated capture.
- **Fog of war.** Engine and pipeline labels see the true state, hidden defenders included. They are ex-post outcome labels and never inputs: the probes use only the features the policy saw.

Tracing doesn't change play. This is tested: the results are identical with and without `-trace`, and every decision's scores reconcile with its probabilities.

### `tidepuzzle analyse -trace FILE[,FILE...]`
It reads only one split, `dev` by default. `-split test` is refused, and the decisions it skips are counted per split in the output. Collections (natural, enhanced) are always reported separately. For each label kind (`-labels`, default all) it reports four parts, A to D.

**A. Collisions.** Known-label attack options (win or lose) sharing a feature vector while labels differ:
- exact matches, and near matches within `-near` (L∞, default 0.02);
- for all features, and for "mechanics" (without the heuristic's rank and pick, features 9 and 11);
- conflicts within the same decision are counted separately;
- with examples.

A large conflicting share means the features can't separate those options at all.

**B. Contrasts.** Per feature: winners minus losers within mixed decisions (a win and a lose among the attack options), averaged over decisions. It comes with a lineage bootstrap interval, a standardised size, and the share of decisions where the sign is positive.

**C. Probes.** Pairwise rankers fit on out-of-fold grouped data:
- folds are by lineage hash (`-folds`, default 5), so variants of a position never sit on both sides;
- standardisation is fit on the training folds only;
- each decision weighs the same.

There are two models (linear, and linear plus 32 tanh units), each on all features and on mechanics. They are compared with the network's own scores, the hint, and uniform choice. Measures:
- **concordance:** the share of (win, lose) pairs ranked right, ties counting half; uniform is 0.5;
- **top-1:** the top-ranked option wins; uniform is W/K;
- the probe's concordance minus the network's, with a lineage-clustered interval.

**D. Hold.** Per decision:
- P(hold), P(attack), P(win) and the unknown mass;
- P(win | attack) against uniform (wins / attack options);
- how often hold is the argmax or taken;
- decisions with zero attack mass.

Categories: all, winnable, no known win, mixed, first and later pick, oracle feasible and infeasible.

Both uniform summaries are printed: the mean of 1/K, and 1/mean K. Single-option decisions are counted and left out of the rates.

The probability columns and P(hold) also get lineage-clustered 95% intervals (`-boot`, default 1000), all seeded (`-seed`).

## Commands (v15105)
```bash
go run ./cmd/tideworker -attack-diag 400
```
```bash
go run ./cmd/tideworker -attack-diag 400 -attack-diag-hint 0
```
```bash
go run ./cmd/tidepuzzle evaluate -input natural.jsonl -checkpoint latest -trace natural-trace.jsonl -out natural-eval.json
```
```bash
go run ./cmd/tidepuzzle generate -collection enhanced -input natural.jsonl -variants 3 -out enhanced.jsonl
```
```bash
go run ./cmd/tidepuzzle evaluate -input enhanced.jsonl -checkpoint latest -trace enhanced-trace.jsonl -out enhanced-eval.json
```
```bash
go run ./cmd/tidepuzzle analyse -trace natural-trace.jsonl,enhanced-trace.jsonl -out attack-analysis.json > attack-analysis.txt
```

Fit and freeze the linear probe (natural, dev, pipeline label, mechanics features), and check it once on validation:
```bash
go run ./cmd/tidepuzzle analyse -trace natural-trace.jsonl,enhanced-trace.jsonl -labels pipeline -probe-out attack-probe.json
```
```bash
go run ./cmd/tidepuzzle analyse -trace natural-trace.jsonl,enhanced-trace.jsonl -labels pipeline -split validation -probe attack-probe.json
```
To see whether a better attack ranking places higher in full games, use `tideworker -bench … -bench-attack-rank-b probe -bench-attack-probe FILE -bench-out result.json`. See `docs/ATTACK-FEATURES-FINDINGS.md` for the protocol.

Traces are large (about 4 KB per decision). Keep them out of the repository and share the analysis output.

## Reading it
| Finding | Reading |
|---|---|
| Many conflicting collisions (high "wins near a lose") on `pipeline` | Missing information: the features can't tell those apart. Next, consider a feature (an approved schema change). |
| Probes clearly beat the network (concordance minus network above 0, interval clear of 0), but not on collisions | Learning: the information is there, PPO doesn't extract it. Next, consider a training or credit-assignment experiment. |
| Probes ≈ network ≈ uniform, few collisions | The labels are noisy, or the signal lies outside single options (multi-launch plans). Nothing to fix in the features. |
| P(hold) high in "no known win" and low in "winnable", P(win given attack) above uniform | Rational restraint. |
| P(hold) similar in both | The head doesn't condition holding on winnability. |
| First and later picks differ sharply | Sequencing: look at later-pick features. |
| Static and engine labels disagree often | Hidden defenders or travel matter; the static fight misleads the hint. |

Findings decide one next experiment, or an explicit "insufficient evidence". They come from dev only.
