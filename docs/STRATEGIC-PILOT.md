# Strategic continuation-value pilot (read-only)

Does the current policy leave finishing-place value on the table at attack decisions it can already express? This is a local diagnostic under a stated continuation population, not a search for optimal moves. It changes no network, feature, reward, rule or training. The opt-in hooks (`policy.Policy.Force`, `engine.Game.Reseed`) are nil or unused in play.

## Estimand
`Q(s, a) = E[finishing-place reward of the actor | force option a once at decision s, then every seat follows its frozen networks to the normal end]`, measured against the network's own choice at s.
- **Reward:** the production table, `+1, .6, .4, .2, .1, −.1, −.2, −.4, −.6, −1`. Ore, betrayals and attacks are explanatory only.
- **Continuation population:** the pinned checkpoint in all ten seats, all active, sampling at temperature 1, no reputations.
- **Scope:** these are conclusions about stochastic continuations, not greedy benchmark strength.

## How a branch is made (fidelity)
- **Snapshots aren't used.** `Game.Clone` gives fresh bots, losing each agent's memory, relations, pending orders and random streams.
- **Replay instead.** A branch **replays the source game from the start** with the same seeds. Engine and agents are deterministic, so at the chosen actor's N-th attack decision everything is as it was, including earlier picks in the same check-in and crew already committed.
- **The force.** It checks the options' fingerprint, takes the chosen option once, and lets the normal pipeline run: escort, sizing, legality, later picks, every other agent.
- **Replicates.** Right after that step, every seat's samplers and the engine's random stream are reseeded with the replicate seed, which is the same for every option of a state (matched). Histories still diverge after different actions.
- **Checks:**
  - A forced no-op without reseeding must reproduce the source game exactly (end state hash and reward). This runs for every state before any continuation. `-strict` (on by default) stops if any fails.
  - A stale fingerprint or an unreachable decision forces nothing and is recorded as invalid, not dropped.
  - Whether a forced attack actually launched is recorded. Refused launches stay in the results.

## Sampling (fixed before any outcome)
**States:** one per independent source game.
- Source game i gets stratum `[hold, attack, package, reserve][i mod 4]` (baseline hold, baseline attack, a package option offered, a reserve option offered) and phase `[early, mid, late][(i/4) mod 3]`.
- One of that game's decisions (any seat, any pick) in both is chosen uniformly with a seeded draw. Fallbacks (any phase, then any decision) are recorded.
- The sample is enriched, not representative: strata are reported separately and not weighted.

**Candidates:** up to 6, in this order:
1. the network's choice;
2. hold;
3. the most likely other option;
4. the most likely reserve option;
5. the most likely package option;
6. one seeded random option;

then more by probability or at random. Options not played are counted. Production options only.

## Analysis (winner's curse)
- **Primary.** Replicates 0–7 are discovery and 8–15 confirmation. For each state, the alternative with the best mean paired difference on discovery is selected, and its paired difference is **measured on confirmation only**. The mean over states comes with a 95% interval from resampling source games.
- **Prespecified, all replicates, no selection:**
  - hold where the network attacked;
  - the most likely attack where it held.
- **Exploratory:** the discovery maxima, clearly labelled as biased upwards. Per-state differences of every alternative.

**Also reported:**
- per-stratum results;
- the share of states with a positive or clearly positive (own t interval) held-out difference;
- ore, betrayals and attacks differences;
- counts: states, failed replays, source games, candidates, continuations, invalid ones, refused launches, unique trajectories, fallbacks.

## Commands
All in one go: `bash scripts/cv-pilot.sh`. It builds, runs the smoke test, stops if any replay check fails or any continuation is invalid, runs the pilot and analysis, then pushes the outputs to `data/cv-pilot`. Or step by step:
```bash
go build -o /tmp/tidecv ./cmd/tidecv
```
```bash
/tmp/tidecv run -networks 15105 -states 10 -out cv-smoke.jsonl
```
```bash
/tmp/tidecv analyse -in cv-smoke.jsonl
```
```bash
/tmp/tidecv run -networks 15105 -states 100 -out cv-pilot.jsonl
```
```bash
/tmp/tidecv analyse -in cv-pilot.jsonl -out cv-pilot-analysis.json > cv-pilot-analysis.txt
```

- **The smoke run** is 10 states × 6 options × 16 replicates (960 continuations). It checks replay fidelity and cost; it supports no strength claims.
- **The pilot** is 100 states, at most 9,600 continuations: the cap is enforced, and raising it needs `-max-continuations`.
- **The seed** is 1. A follow-up must use new seeds and source games.

## Reading it
| Result | Response |
|---|---|
| Material positive held-out uplift across ordinary states | Investigate why the policy doesn't rank those actions; compare critic quality; propose a separate value-aware experiment |
| Uplift concentrated in hold decisions | Investigate restraint and value estimates separately; no global attack-rate target |
| Uplift concentrated in package or reserve states | Consider targeted scenario-start PPO or specialist selection, with normal reward |
| Little uplift, tight intervals | Deprioritise attack ranking; look at training dynamics, opponent diversity, the critic |
| Wide intervals or failed replays | Inconclusive; improve sampling or fidelity only if justified |

A null result can come from limited candidates, sample size, variance or genuinely good choices; it doesn't prove optimality. A positive one is conditional on this population. Nothing here trains anything. Q estimates stay out of PPO.

Results for v15105: `docs/STRATEGIC-PILOT-FINDINGS.md`.
