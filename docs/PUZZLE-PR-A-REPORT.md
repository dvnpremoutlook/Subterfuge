# Puzzle PR A: evaluation results

**What this is.** Results of the evaluation-only puzzle system (`cmd/tidepuzzle`, package `puzzle`) on the trained agents at **v11073**, from 60 games recorded with v11073's own play. Nothing in this PR changes networks, rewards, game rules or training. Per the brief, work stops here, before PR B: the results below are meant to choose the package design.

## 1. What was built
- **Recording and exact replay.**
  - `tidepuzzle record` (and `tideworker -record-dir`) save a game's seed, config, names and every order.
  - A position is rebuilt exactly by replay to the step just before any seat acts at hour T. It's checked by a full-state fingerprint.
  - Recording on or off gives identical games, and recordings rebuild bit-identically (tested).
- **Engine helpers** (`engine/edit.go`): port, shield and specialist edits for building puzzles, `StateHash`, `OffersMade` and `PredictPortFight` / `CrewToTake`. They're never called in normal play.
- **Exact single-fight oracle.**
  - Every package of the source's eligible combat and attacking specialists × every crew amount 0..available, through the engine's own combat code.
  - Instances of one kind at one port are treated as interchangeable.
  - The certificate status is `exhaustive`, or `budget_exceeded` (never claimed certified).
  - It keeps the undominated plans (crew, specialists, fireships) plus named choices: crew only, fewest specialists, least crew, and safety margin (+20% defenders).
  - **Defenders are estimated at arrival:** a shield that's on recharges, and shipyards produce (an upper bound).
- **Two information modes.** *Visible* uses only the acting player's observation and defines the answers. *Full* uses the true state and is a diagnostic.
- **Engine-verified answers.**
  - Every shortlisted plan (and an all-in plan as a last resort) is played forward on a cloned game, with other seats idle and pending orders still executing.
  - **Only plans that capture are accepted.** Static-only winners are kept separately.
  - Restraint puzzles must fail even all-in.
- **Quality data:**
  - counterfactuals re-solved, not single removals: without each kind, defenders +10%, shield +25%, an added defending marine or gunner;
  - "essential" kinds (no plan at all without them);
  - knife-edge labels.
- **Collections:**
  - **Natural**, mined from recordings;
  - **Enhanced:** natural plus edits, checked for plausibility against the unedited parent. Specialists are added within the hire bound, or swapped for the actor's own non-combat ones; failures are relabelled extreme;
  - **Extreme:** constructed, with 6–14 specialists;
  - **Regression:** the fixtures A/B/C, restraint, counter, stacking, tie and split-force;
  - **Split-force pilot:** two launches sharing specialists and crew, with an exhaustive joint search.
- **Puzzle files.**
  - JSONL schema v1: the answer is separate from the input, and there's a content hash.
  - Games are stored once in a `.records.jsonl` sidecar, keyed by content hash.
  - Splits are by lineage (source game or template; 60/20/20 dev/validation/test), with a manifest.
  - `tidepuzzle verify` rebuilds every position and recomputes every certificate. All puzzles verify.
- **Real-policy evaluation.**
  - The unchanged policy plays the puzzle's check-in (greedy by default, or sampled), with optional trace hooks recording every attack option offered and every go-or-stay decision.
  - The policy's own orders are played forward.
  - Reported: coverage (`reachable`, `offered_no_capture`, `not_offered`, measured on the policy's own path), solve rates, restraint accuracy, execution, regret, and failure examples.

## 2. The data
| Collection | Puzzles | Capture: static-feasible | Capture: engine-verified | Restraint | Notes |
|---|---|---|---|---|---|
| natural | 97 | 80 | **55** | 17 | from 60 games; 3 restraint candidates dropped (all-in captured in the engine) |
| enhanced | 178 (+29 relabelled extreme) | 173 | 109 | 34 | plausibility checked against the parent |
| extreme | 120 | 111 | 111 | 9 | 6–14 attacking specialists; signalman for visibility |
| regression | 8 | 7 | 7 | 1 | A/B/C reproduce 6/7/5 essential specialists |
| split pilot | 41 attempted | 41 | **28 verified** | – | joint plans verified in the engine |

- Every search was exhaustive.
- Most puzzles are knife-edge (80 of 97 natural), consistent with the review.
- **Natural positions rarely stack specialists:** at most 3 eligible combat specialists at a port, 2.1 on average. Most natural solutions need 0–2.

## 3. The policy (v11073, greedy) on the puzzles
| Collection | Capture, engine-feasible | Reachable | Offered, no capture | Not offered | Solved | Solved when reachable | Restraint correct |
|---|---|---|---|---|---|---|---|
| natural | 55 | 19 | 5 | 31 | 6 | 2/19 | 17/17 |
| enhanced | 95 | 23 | 7 | 65 | 6 | 0/23 | 33/33 |
| extreme | 111 | 42 | 0 | 69 | 39 | **39/42** | 9/9 |
| regression | 7 | 0 | 0 | 7 | 0 | – | 1/1 |
| split pilot | 28 | 9 (per target) | 4 | 15 | 0 | 0/9 | – |

(The enhanced row is the 178 plausible puzzles; its 29 stress-only variants are reported as extreme in the full report.)

### Why solvable targets were not offered
| Collection | Cheapest verified plan needs the 8-crew reserve | Fits only without the 4-crew margin | All-fighters package fits, but not offered (3-per-pick limit, cheapest targets first) | Other |
|---|---|---|---|---|
| natural (31) | **27** | 1 | 0 | 3 |
| enhanced (74) | **56** | 2 | 3 | 13 |
| extreme (69) | 17 | 4 | **39** | 9 |
| regression (6) | **6** | 0 | 0 | 0 |

## 4. Findings
1. **Representation is the main gap, before learning.** Most solvable targets are never offered as a winning option. In real positions this is mostly the **fixed 8-crew reserve**, a hand-written policy constant: the plan needs crew the policy never commits. In extreme positions it's mostly **package generation**:
   - a package is always *all* fighters at the source;
   - at most 3 package options per decision, filled in target order;
   - so cheap targets use up the slots. In one traced case (ext-7-0) the policy was offered all 13 fighters for three minor ports and never for the real target.
2. **When the right option is offered in simple positions, the policy takes it:** 39 of 42 in extreme puzzles with a single enemy. In real and enhanced positions it usually attacks elsewhere or holds back instead (2/19 and 0/23). That's a target-choice question, not necessarily an error: the puzzle's objective is a diagnostic, and other targets may be better.
3. **Bundling wastes specialists.** The learned escort/attack choices sent all 13 fighters with a 5-crew grab of a minor port. A "fewest specialists" option doesn't exist today.
4. **Restraint is built in, not learned:** 100% correct everywhere. Hopeless targets are never offered, because the policy only offers attacks its own sizing says win.
5. **The static fight is optimistic in real games.** Of 80 natural capture puzzles that look winnable in the static fight, only 55 have any plan, even all-in, that captures in the engine. *(Corrected in PR B: on 379 puzzles, most such failures come from defending specialists the actor can't see without a signalman, not from ships under way. See `PUZZLE-PR-B-REPORT.md`.)* The live policy sizes attacks with the same kind of static estimate, so its attacks in real games are likely over-optimistic too. This is worth a separate look.
6. **Multi-order plans aren't expressed.** The split-force pilot has 28 engine-verified two-launch plans, and the policy solved none. Half the time one of the two targets wasn't offered at all.

## 5. Recommendation for PR B
Address representation first, measuring each change with these puzzles and with full-game benchmarks:
1. **Offer packages as trade-offs:** fewest specialists, least crew and a safety margin, from the exact oracle within a CPU budget, instead of "all fighters". Raise or rework the 3-per-pick limit so the target, not the cheapest port, decides.
2. **Let the escort head refine the package one specialist at a time,** with features for the crew still needed and the marginal effect of each specialist.
3. **Revisit the fixed reserve** as a learned or offered choice: for example, an option to commit the reserve when a capture needs it.
4. **Separately:** estimate in-flight ships in attack sizing (finding 5).

Each change should be judged by puzzle coverage (aiming for fewer "not offered") and, above all, by paired full-game benchmarks against v13229 and v11073.

## 6. Commands
```bash
go run ./cmd/tidepuzzle record -checkpoint latest -games 60 -out rec.jsonl
go run ./cmd/tidepuzzle generate -collection natural -input rec.jsonl -out natural.jsonl
go run ./cmd/tidepuzzle generate -collection enhanced -input natural.jsonl -variants 3 -out enhanced.jsonl
go run ./cmd/tidepuzzle generate -collection extreme -n 120 -min-specs 6 -max-specs 14 -out extreme.jsonl
go run ./cmd/tidepuzzle generate -collection regression -out regression.jsonl
go run ./cmd/tidepuzzle generate -collection split -input rec.jsonl -n 40 -out split.jsonl
go run ./cmd/tidepuzzle verify -input natural.jsonl
go run ./cmd/tidepuzzle evaluate -input natural.jsonl -checkpoint 11073 -out natural-report.json
```
Generating and evaluating everything above took a few minutes on 4 cores; evaluating 97 natural puzzles took 2 seconds. The datasets aren't committed: they're regenerated from recordings, with fixed seeds.
