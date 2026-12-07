# Critic experiment (Experiment 5)

**Hypothesis.** A stronger value baseline gives more full-game improvement per game and per hour, with the same PPO, actor and finishing-place reward. The existing critic explains about 42% of outcome variance. That leaves room for a better predictor, but doesn't show the critic is the bottleneck. This tests it; it doesn't assume it.

**Why now.** The learning-rate experiment kept 0.003 (`docs/LEARNING-RATE-FINDINGS.md`). The critic is the next distinct lever, and this is the first experiment screened on several training seeds. Seed 1 and seed 2 of one setting disagreed by more than their benchmark intervals, so a single seed is no longer enough.

## The existing critic (audited)
- **Per agent and model family** (tactics, diplomacy), one value head per decision head. Each head is a 32-unit tanh net plus a linear term. It reads:
  - the decision's **mean option** (what all options share);
  - the 16 observation-only **situation** features (`policy.StateNames`: ore, hour, ports, crew and cap, visible threat, rigs, shipyards, reactors, free specialists, players alive, ore rank, leader's ore, pacts, ore rate).
- **Training.** Its target is the seat's finishing reward against its game's table, in SDs, clipped to ±3. The loss is per-sample ½(z − V)², weighted 1/steps per seat. Advantages are fixed before each update. Policy and value heads share one Adam (rate 0.003) and one gradient-norm clip (1).
- **Already present:** a state summary that is observation-only. So re-adding it wouldn't be an experiment.
- **Absent:** sharing across heads (each head's critic learns only from its own decisions), any feature of ships at sea, per-port exposure, specialists in transit or captive, projected ore, committed launches, and where a decision falls in its check-in.

## Treatment: residual, head-conditioned state critic
```text
V_control   = V_head(mean option, situation)                      (unchanged)
V_treatment = V_head(mean option, situation) + R(x, head)
R(x, head)  = OutB[head] + Out[head] · tanh(W·x + B),  64 hidden units
x           = 30 critic features, one-hot head, ln(options)/3
```
- **One R per agent and family**, shared by that family's heads. Its trunk learns from every decision the agent makes, and a separate scalar readout serves each head. Nothing is shared across agents.
- **Size.** Tactics has 36 inputs and 2,693 parameters; diplomacy has 35 inputs and 2,564 parameters.
- **Initialisation.**
  - W is deterministic N(0, 1/inputs), the same for every agent, family and seed (`learner.ResidualSeed`). B is 0.
  - Out and OutB are **zero**, so R adds exactly 0 at the start: the same values, advantages and first policy update as the control.
  - Not every layer is zero: the trunk can learn as soon as the readouts move.
- **Inputs, `x`.** All are computed from the player's own observation before the choice, and are identical whichever option is chosen.
  - The 16 situation features (as above).
  - 13 extras (`policy.CriticExtraNames`):
    - crew at sea, and ships at sea;
    - the largest visible hostile crew heading to one of my ports;
    - the share of my ports that are threatened;
    - the share of my ports where the visible incoming hostile crew exceeds the garrison;
    - crew in my ports;
    - my specialists aboard ships, my specialists held captive (where visible), and others' specialists captive with me;
    - my projected ore at the time limit at my current rate, and the best other player's (public ore and rates; /victory, clipped to [0, 3], /3);
    - launches committed but not yet sailed;
    - pact room.
  - 1 context feature: how many decisions this check-in made before this one (`c_pick/8`).
  - The head identity and the size of the option set (ln(n)/3). The option set is known before the choice.
  - Hidden ships and ports aren't counted. They are unknown, not zero, and nothing claims otherwise. No future, outcome, chosen action, puzzle or engine truth enters.
  - All scalings are fixed. There is no learned normalisation.
- **Training.**
  - **One value loss** on the combined estimate, against exactly the control's target and weights. Both parts get the gradient of the same ½(z − V_head − R)².
  - **Same rate and schedule:** Adam at 0.003, 3 epochs, the same batch.
  - **Advantages** are z − (V_head + R) from the behaviour networks, computed once before the update and fixed for all epochs. The actor's gradient doesn't pass through either critic.
  - Probability bookkeeping and actor-loss weights are unchanged.
- **Implementation necessities, stated before launch:**
  - **The residual has its own gradient-norm clip (1) and its own Adam moments.** In production, policy and value heads share one norm clip. Adding R's gradient to that norm would rescale the actor's step whenever it clips, which is an actor change. With the separate clip, the actor's gradient and clip factor are exactly the control's for the same advantages.
  - **One coupling remains, as in production.** From epoch 2 the combined estimate has moved, so the existing value heads' gradients differ from the control's. The shared clip covers policy and existing value heads together, so if that norm exceeds 1 the actor step can be scaled slightly differently. That's the production critic's existing coupling, not a new path.
- **Unchanged:** actor architecture, inputs and initial weights; hints; candidate generation; reserve attacks; inference (play never reads R); learning rate; clip; entropy floor; epochs; batch; temperature; league; reward; rules; per-agent models.

## Recording, checkpoints and rollback
- **Recording.** Every decision now records the 30 critic features (`policy.CriticStateOf`) instead of 16. The existing value heads read only the first 16, and a test checks that training is bit-identical either way. Computing them touches no random stream, and seeded games are unchanged (golden and replay tests pass).
- **Checkpoints.** R is the optional `res` field of a network. A control network serialises exactly as before: no field, the same hashes. A treatment network saves R with every version, and R round-trips, validates and restores. Inference and older code load both kinds.
- **Restore and rollback.**
  - Restoring a control version drops R. `-rollback-to 20525` brings back the production critic.
  - Each arm restores v20525 with Adam moments reset, and sets R fresh (treatment) or none (control). The start's weights hash is checked before training.
  - No arm reuses another's weights. Runs are uninterrupted, and a resume would be recorded.
- **Rollback is now refused while a worker trains** (the training lock). Otherwise a worker's next update would overwrite it.

## Design
| | Control | Treatment |
|---|---|---|
| Start | v20525 | v20525 (same weights hash) |
| Critic | existing | existing + R |
| Learning rate, PPO, league, reward | production (0.003) | identical |
| Training seeds | 11, 12, 13 | the same, paired |
| Games | 50,000 per seed | 50,000 per seed |

Total: 300,000 games in 6 runs. Seed 1 and seed 2 took about 0.8 h per 50,000 games; the real time will be measured, including R's overhead.

**Seeds, fixed now:**
- **Training.** Job seed 1,000,003·k for k = 11, 12, 13. These differ from every earlier experiment (k = 1, 2), and within a seed both arms share the game schedule (the same current and past seats game by game).
- **Benchmarks.** Game seeds are k·7,919 + pair index: 87,109–92,108, 95,028–100,027 and 102,947–107,946. Equal wall time uses (k + 7,919)·7,919 + pair index. Earlier runs used k = 1, 2, so there is no overlap. Both arms of a seed play the same maps against each anchor.

**Arm order alternates** to offset drift in machine speed: seed 11 base first, seed 12 residual first, seed 13 base first.

**Benchmarks** are greedy, seat-swapped and map-paired, with finishing-place reward. Intervals are clustered by map pair. Per seed:
1. **Treatment vs matched control at equal games: 5,000 pairs (primary).**
2. **Treatment vs matched control at equal wall time: 5,000 pairs.** This uses the last snapshot (every ~2% of games) at or before the faster arm's training time. That rule is fixed; the best checkpoint is never picked.
3. **Each arm vs v20525: 1,000 pairs.** This is the champion comparison, separate from adoption.
4. **Each arm vs the held-out panel v15105, v13229, v9000, v11073: 1,000 pairs each.** Equal anchor weights, the same maps for both arms. None of them is a training opponent.

Win share is of decided games (no-winner games excluded, as in every earlier report). Place difference is mean finishing-place reward A − B.

**Telemetry from the actual training**, per arm and family, over the run and its last 100 updates:
- explained variance, on each batch before the critic learns from it (held out from that update): combined, the existing heads alone, and per head;
- value bias (mean z − V), value loss, advantage SD;
- policy gradient norm, R's gradient norm, R's output SD;
- KL, clip fraction, entropy;
- non-finite signals, and games per hour.

These explain outcomes; they can't override the benchmarks. A smaller advantage spread isn't necessarily a smaller gradient variance.

## Three-seed screen (frozen before training)
Each seed is one paired sample, weighted equally. Map-pair intervals are reported per seed and **not** pooled into an interval for the method. The report shows every seed, mean, sample SD, range, and a paired t interval (df = 2: very imprecise, descriptive).

**Pass only if all hold:**
1. Mean equal-games head-to-head share ≥ 52% and mean place difference > 0.
2. At least 2 of 3 seeds favour the treatment on both share (> 50%) and place (> 0).
3. Mean equal-wall-time share > 50% and mean place difference > 0. A seed with no earlier snapshot that differs uses its equal-games result.
4. Held-out panel (treatment − matched control, equal anchor weights, mean over seeds): place contrast ≥ −0.01 and share contrast ≥ −1 point. Every anchor and seed is reported. **An anchor with a clearly negative place contrast (interval below 0) in ≥ 2 seeds holds a pass for review**, and blocks automatic promotion.
5. Every treatment run completes without a guard stop, failure or non-finite update. An instability stop counts against the treatment. A correctness or infrastructure failure may be rerun with the same seed after a fix, and the exclusion is disclosed. A failed control makes the seed incomplete.

The report computes this (`across_seeds`, `across_seed_rule`). The thresholds are not relaxed after results.

| Result | Action |
|---|---|
| Pass | Confirm: two more paired seeds (14, 15), identical configuration (`FIRST_SEED=14 SEEDS=2`). Report all five together. The combined mean must meet the same rules, a majority of the five must favour the treatment on both measures, and the two new seeds must not reverse the mean. Highly heterogeneous results: keep production and review. |
| Fail | Keep the existing critic and 0.003. No retuning of R and no diagnostic PRs. Next, propose a controlled PPO-epoch or capacity experiment, also on paired seeds. |
| Narrow miss from seed variance alone | Stop, unless more seeds are approved explicitly with a fixed rule. |

**Adoption is not promotion.** A confirmed R changes the future training configuration, not the production networks.
- Production stays at v20525 until a challenger beats it on fresh maps. The predeclared rule: share ≥ 52% with its interval above 50%, a place difference with its interval above 0, and no anchor-panel harm.
- When choosing among several checkpoints, the chosen one is confirmed on fresh seeds.
- If R confirms but no checkpoint beats v20525, the next training starts from v20525 with R.
- Never promote an arm just because it was less bad than the other.

## Running it
```bash
bash scripts/critic-exp.sh
```
The script:
1. builds from a fresh worktree with the commit embedded, and records provenance;
2. pins v20525, v29403 and v32565, and rolls production back to v20525. This is refused if a worker is training;
3. runs a smoke test: 500 games per arm, one seed. It stops unless:
   - every anchor loads and both arms update;
   - exactly one arm has R, and R learned in both families;
   - no signal is non-finite, the rate is 0.003, and the build has a revision;
4. runs 6 × 50,000 games, then 5,000-pair head-to-heads and 1,000-pair anchor and champion benchmarks;
5. rolls production back to v20525 again; every arm's end is pinned;
6. pushes the outputs to `data/critic-exp`.

**Prerequisites:** Postgres, and no other training worker or heavy load.

Results: `docs/CRITIC-FINDINGS.md` (failed the screen: rules 1, 2 and 5; the residual critic added no predictive power; existing critic kept).

**Options:** `FROM`, `ANCHORS`, `GAMES`, `SEEDS`, `FIRST_SEED`, `PAIRS`, `H2H_PAIRS` and `PIN` override the defaults. The worker's equivalent is:
```bash
tideworker -experiment critic=base,residual -exp-from 20525 -exp-games 50000 \
  -exp-seeds 3 -exp-first-seed 11 -exp-anchors 15105,13229,9000,11073 \
  -bench-pairs 1000 -exp-h2h-pairs 5000 -exp-out critic-exp.json
```
