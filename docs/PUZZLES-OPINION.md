# Specialist puzzles: assessment and recommendation

**What this is.** A review of the proposal "Tidebound — Advanced Specialist Puzzle Training" (engine-verified tactical puzzles to teach agents complex specialist combinations), checked against the current code and training data. Written 1 Dec 2026, after PR #21.

**Bottom line.** Puzzles are worth building **as an evaluation and diagnosis tool**, and as a guide to improving the attack options the policy is offered. **Training on them** (supervised labels) should wait until evaluation shows a real gap, and needs the owner's approval because it adds a new kind of learning signal next to PPO.

---

## 1. Context: where training stands

- **Strength.** The agents (v11073 and later) beat every earlier saved version: 70% against v4250 and 73% against v1500 in paired benchmarks, with cross-play transitive.
- **Plateau.** Since about v9000, training has levelled off.
  - A controlled experiment from v11073 (48k games per arm) found batch 32 and batch 96 **exactly even** head to head: 50%, 95% interval 43–56%.
  - Neither arm clearly improved on its start: 54% each, intervals including 50%.
- **What each learned decision adds.** Each decision head was benchmarked playing its hand-written hint instead of the network (the hint side's share of games won):

  | Heads replaced by hints | Hint side wins |
  |---|---|
  | attack | 3% |
  | hire | 26% |
  | escort + place (specialist handling) | 40% |

  Specialist handling is learned and useful, but it is a **moderate** lever compared with attack choice.
- **Specialist use in play.** About 5% of attacks carry specialists and about 4% are planned around a package. There are about 8–9 specialist moves and about 1 capture per game.

## 2. The proposal's example puzzles are correct

I ran the three hand-derived examples through the engine's own combat code (`engine.PredictPortFight` runs the real `combat` function on a copy), including an exhaustive search over every subset of the listed specialists:

| Puzzle | Full package | Remove any one specialist | Smallest winning subset (exhaustive) |
|---|---|---|---|
| A: 6 essential, 40 crew vs 60 + 24 shield + 2 gunners | captures, 6 crew left | every removal loses | 6 |
| B: 7 essential, 40 crew vs 70 + 32 shield + 2 gunners | captures, 5 crew left | every removal loses | 7 |
| C: 5 essential (fireship), 32 crew vs 66 + 20 shield + 2 gunners | captures, 2 crew left | every removal loses | 5 |

The document's arithmetic matches the engine to the crew, including the tie rule: in A without the breacher, 38 against 38 means the defender holds.

**The solver mostly exists already.** For a single fight, the predictor is exact (it *is* the engine's combat code), and checking every subset of up to about 16 specialists is fast. No separate rules model is needed.

## 3. Caveat: these puzzles are knife-edge

The same check gives the **least crew needed** once a specialist is removed:

| Puzzle A without… | Crew needed instead of 40 |
|---|---|
| breacher | 41 |
| a gunner | 43 |
| bosun | 45 |
| agitator | 46 |
| marine | 52 |

So each "essential" specialist replaces only a few crew; the marine, at 12, matters most. The puzzles mostly test **precise arithmetic at one crew count**, and slightly different numbers make most of the package unnecessary. That's fine for checking that the engine and solver agree. It is weak evidence that such packages matter in real games.

## 4. Where puzzles would really help

### 4.1 Measuring what the policy can express ("candidate coverage")
In the current attack decision, a specialist package is **all combat and attacking specialists at the source port**:
- the agent can't pick a subset;
- each target gets at most one package option;
- at most three package options are offered per pick.

When the right answer is a particular subset, or no attack at all, the policy may simply have no option that expresses it. That's an architecture gap, not a learning gap, and more PPO training can't fix it. A puzzle suite measures it directly: for each puzzle, does any sequence of offered options reach an accepted solution?

### 4.2 Better options from the exact solver (mechanics, not strategy)
If coverage turns out low, the fix fits the project's principle of hardcoding mechanics, not strategy:
- offer the **smallest winning package** for a target;
- possibly also a package with extra safety margin;
- alongside crew-only and no-attack options.

The predictor makes this cheap for the handful of specialists at one port, and caching per check-in is possible if profiling demands it. The network still decides whether attacking is worth it; no labels are needed.

### 4.3 Restraint and counter checks
Puzzles where the right answer is "don't attack": a visible marine neutralises the gunners, the win leaves home or the Commodore exposed, or the target isn't worth the specialists. These test judgement that benchmarks only show indirectly.

## 5. Why I'm cautious about training on puzzles

1. **Realism.**
   - Each player hires about 16 specialists over a whole game (one offer every 18 h), spread across ports and roles.
   - Six or seven combat specialists stacked at one port against a 60–70-crew fortified port is rare in real play.
   - Training on synthetic stress tests risks fitting a distribution the agents never meet.
   - Puzzles for evaluation, and especially for any training, should be **mined from real self-play positions**.
2. **Specialists are not the main lever.** Specialist handling already beats its hint (the hint wins 40%), and the plateau survived batch-size changes. A large puzzle-training system might not move the full-game benchmarks, which are the only measure that matters.
3. **Supervised labels change the training method.** Teacher answers are a new learning signal next to the on-policy PPO updates. They need careful bookkeeping: never mixed into PPO's buffer, accepted-solution sets instead of single labels, and no labels for options the policy can't produce. That is a design decision for the owner.
4. **A simpler alternative that stays within the current rules: scenario-start self-play.** Start ordinary training games from interesting real mid-game positions (for example, a port holding several combat specialists next to a fortified enemy port) and play them out with the normal finishing-place reward. No labels and no new objective; the agents just see those situations more often.

## 6. Recommendation (in order)

1. **An evaluation-only puzzle suite** (the proposal's PR A, trimmed):
   - **Sources:**
     - single-fight puzzles mined from real self-play positions where a port held two or more combat or attacking specialists within reach of a visible enemy port;
     - the three anchors above, as engine-agreement fixtures;
     - restraint and counter cases.
   - **Certification:** each puzzle is certified by checking every subset and crew count with the real combat code, and records its accepted solutions and the best rejected alternatives.
   - **Reports:** candidate coverage, the current policy's solve rate (overall and when the solution is reachable), restraint accuracy, and the per-specialist counterfactuals.
   - **Engine:** no network, reward or rule changes.
2. **If coverage is low:** add minimal-winning-package options to the attack decision, using the solver at play time within a CPU budget. Judge it only by paired full-game benchmarks against v11073 and v9000.
3. **Only if 1 and 2 show a real remaining gap, and with approval:** scenario-start self-play first, then supervised puzzle training if still needed, from a pinned checkpoint, compared with ordinary PPO at equal game and wall-clock budgets.

In parallel, the plateau work continues without code: the opponent-variety experiment

```bash
go run ./cmd/tideworker -experiment fixed=none,1500+4295+9000 -exp-from 13229 -exp-games 48000 -exp-anchors 9000,12574
```

and, if useful, learning-rate and epoch experiments, which need a small addition to the experiment runner.

## 7. What would change my mind
- **If the suite shows the policy usually has the right package available but rarely chooses it,** that points to a learning problem. It strengthens the case for scenario-start self-play or supervised fine-tuning.
- **If minimal-package options lift full-game benchmarks clearly** (an interval above 50% against v11073), specialist planning was a real bottleneck, and the larger multi-order puzzle families (split forces, relays, mobility races) become worth building.
- **If neither moves the benchmarks,** the plateau lies elsewhere: opponent variety, step size, or network capacity and inputs. Puzzle work should stay a diagnostic.
