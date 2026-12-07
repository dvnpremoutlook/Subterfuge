# Actor-capacity experiment (Experiment 6)

**Hypothesis.** The width-32 policy heads may lack the nonlinear capacity to represent better interacting tactical and diplomatic play, or may be hard to adapt from a mature checkpoint. Widening them to 64 units without changing the starting policy may let training find refinements that width 32 can't. A negative result rejects this widening under this budget. It doesn't prove the actor isn't capacity-limited, and it doesn't settle the question in general.

**Why now.** Learning rate, opponent curriculum and a stronger critic have each failed to move training from v20525 (`docs/CRITIC-FINDINGS.md`). Five production 50,000-game runs from v20525 all ended level with it or below.

## The actor today (audited)
- Every policy head scores each option as `lin·x + Out·tanh(W·x + B)` with 32 hidden units. There is one head per decision type: tactics has attack, rig, hire, escort and place; diplomacy has answer, propose, partner and stance.
- Each of the 10 agents has its own tactics and diplomacy networks.
- The value heads used the same width constant. That constant is now explicitly the critic's: value heads stay at 32, and only policy heads can be wider (`Net.Width`).

## Treatment: exact widening, 32 → 64
For every policy head of every agent's tactics and diplomacy network (`learner.(*Net).WidenActor`):
```text
lin, W[0:32], B[0:32], Out[0:32]   copied exactly (old rows untouched, not reseeded)
W[32:64]   deterministic N(0, 1/inputs), the existing fan-in initialisation; every row its own draw
B[32:64]   0, as in a fresh network
Out[32:64] 0
```
- **The score is unchanged.**
  - Hidden units are summed in index order, so the new units add exactly 0.0 after the old ones.
  - Scores, probabilities, tie-breaking, greedy choices, seeded draws and recorded probabilities are bit-identical, and nothing is scaled by width. A test checks every tactics head on random options and ties.
  - Benchmarks of widened against original lineups (greedy, seat-swapped, both models, mixed widths at one table) are identical, and so is the first training batch.
- **The new units learn.**
  - Their output weights get gradient at once, since their activations are nonzero and distinct.
  - Their input weights get gradient once the outputs have moved: in the second PPO epoch of the first update.
  - Tests show both steps.
- **Seeding.** The new units' random stream is apart from every gameplay and training stream: `WidenSeed` + fnv64(model) + head. Every agent and head gets its own rows, and each arm gets the same rows. The report records a hash of the new units' initial weights (`widen_hash`).
- **Unchanged:** the critic (value heads, width 32, weights, features), actor inputs, candidate generation, hints, reserve attacks, learning rate 0.003, Adam, gradient clip, epochs, batch, temperature, entropy floor, league, reward and rules. There is no separate learning rate or warm-up for the new units.

**Checkpoints.**
- A widened network records `"width": 64`. A production network serialises exactly as before: no field, the same hashes.
- Validation requires every policy head to match the recorded width and every value head to be 32 wide. A mismatch is rejected, never silently reset.
- Trainers keep widened networks as they are, and revision upgrades keep the width.
- Width-32 anchors, league snapshots and frozen opponents load and play natively next to widened networks.
- **v20525 is never modified.** Each arm restores a copy of it, then widens that copy. Restoring a width-32 version, as `-rollback-to 20525` does, brings back width 32.

**Optimizer, league, reputations.** Both arms start the same way: Adam moments reset (so the new parameters start at zero moments), an empty league and fresh reputations.

## Design
| | Control | Treatment |
|---|---|---|
| Start | v20525 | v20525, widened exactly (weights hash checked before widening) |
| Policy heads | 32 units | 64 units |
| Value heads | 32 units, existing | identical |
| Learning rate, PPO, league, reward | production (0.003) | identical |
| Training seeds | 21, 22, 23 | the same, paired |
| Games | 50,000 per seed | 50,000 per seed |

Total: 300,000 games in 6 runs. The treatment's inference and gradients cost more, and the real time is measured; the treatment gets no extra games. Every arm checks its actor and critic widths before training: 32/32 for the control, 64/32 for the treatment.

**Seeds, fixed now:**
- **Training.** Job seed 1,000,003·k for k = 21, 22, 23. The script refuses to start if any earlier non-smoke job used one. Earlier experiments used k = 1, 2, 11, 12, 13.
- **Benchmarks.** Game seeds are k·7,919 + pair index: 166,299–171,298, 174,218–179,217 and 182,137–187,136. Equal wall time uses (k + 7,919)·7,919 + pair index. These are disjoint from every earlier experiment and from the widening stream.
- Both arms of a seed play the same maps against each anchor.

**Arm order** alternates by seed: seed 21 control first, seed 22 treatment first, seed 23 control first.

**Benchmarks** are greedy, seat-swapped and map-paired, with finishing-place reward and intervals clustered by map pair, as in the critic experiment. Per seed:
1. **Treatment vs matched control at equal games: 5,000 pairs (primary).**
2. **Treatment vs matched control at equal wall time: 5,000 pairs.** This uses the last snapshot (every ~2% of games) at or before the faster arm's training time. That rule is fixed; the best snapshot is never picked.
3. **Each arm vs v20525: 1,000 pairs.** This is the champion screen, not certification.
4. **Each arm vs the held-out panel v15105, v13229, v9000, v11073: 1,000 pairs each.**

Every seed and every incomplete run is reported. No weak seed is restarted.

**Telemetry**, per update and family, as run and last-100 means (`capacity_*` in the arm's health):
- **Update norms:** this update's change to the old policy parameters and to the new units (all, and input weights alone), and the norm of the new units' output weights.
- **Contributions:** RMS of the old and new units' contributions to the score, and their correlation.
- **Ablation:** the mean KL between the policy and the policy without the new units (overall and per head), a read-only ablation.
- **Activations:** the new units' activation variance and saturation share (|tanh| > 0.95).
- **As before:** KL, clip fraction, entropy, advantage SD, critic explained variance, non-finite count, games per hour and decisions.

The contribution and ablation measures come from up to 256 of each batch's own decisions, measured after the update. There is no separate fixed trace: the batch is the current on-policy data. This telemetry uses no random stream and changes no weight. It explains outcomes; it doesn't decide them. If the new units never contribute, that is reported as a failure to use the extra capacity, not as proof that capacity can't help.

## Screen (frozen before training)
The critic experiment's three-seed screen, with seeds weighted equally and map-pair intervals not pooled across seeds. **One change: rule 5 covers control arms too.** A stopped control fails the screen; it isn't "incomplete". Completed seeds are reported, and no number is substituted for a stopped arm.

**Pass only if all hold:**
1. Mean equal-games head-to-head share ≥ 52% and mean place difference > 0.
2. At least 2 of 3 seeds favour the treatment on both share (> 50%) and place (> 0).
3. Mean equal-wall-time share > 50% and mean place difference > 0. A seed with no earlier snapshot that differs uses its equal-games result.
4. Held-out panel (treatment − matched control, equal anchor weights, mean over seeds): place contrast ≥ −0.01 and share contrast ≥ −1 point. **An anchor with a clearly negative place contrast (interval below 0) in ≥ 2 seeds holds a pass for review.** Every anchor and seed is reported.
5. Every treatment **and control** run completes under the existing guard rules.

The report shows each seed's clustered intervals, the unweighted means, the SD, the range and a df = 2 t interval (descriptive only). Three seeds are a screen, not definitive evidence.

| Result | Action |
|---|---|
| Pass | Confirm with two more paired seeds (24, 25) under the same protocol (`FIRST_SEED=24 SEEDS=2`), with a confirmation rule frozen before that launch. Production architecture changes only after a positive confirmation with no clear held-out harm. |
| Fail | Stop the widening and return to width 32 and v20525. No automatic 128, 256 or a chain of other widths. If the new units never activated, record that implementation finding without claiming a fundamental capacity limit. Next, propose a materially different learning approach (e.g. cross-agent experience sharing with agent identity), designed and approved separately. |

**Champion promotion is a separate gate.**
- A candidate is chosen from these screening benchmarks only. It must then beat v20525 on fresh, independent paired maps, with a positive place reward and no material anchor regression.
- If width improves training but no checkpoint clears that gate, v20525 keeps serving, and a widened copy of it becomes the next experiment's start.

## Running it
```bash
bash scripts/capacity-exp.sh
```
The script:
1. builds from a fresh worktree with the commit embedded, and records provenance;
2. pins v20525, v29403 and v32565 (earlier arms were pinned by their own runs), and rolls production back to v20525. This is refused while a worker trains;
3. checks that training seeds 21–23 are unused;
4. runs a smoke test: 500 games per arm, one seed. It stops unless:
   - every anchor loads and both arms update;
   - the actor widths are 32 and 64, with critics at 32;
   - the new units' output and input weights moved in both families;
   - no signal is non-finite, the rate is 0.003, and the build has a revision;
5. runs 6 × 50,000 games, then 5,000-pair head-to-heads and 1,000-pair anchor and champion benchmarks;
6. rolls production back to v20525;
7. pushes the outputs to `data/capacity-exp`.

**Prerequisites:** Postgres and `psql`, and no other training worker or heavy load.

Results: `docs/CAPACITY-FINDINGS.md` (failed the screen: rules 1–4, with repeated held-out harm; width 32 kept).

**Options:** `FROM`, `WIDTHS`, `ANCHORS`, `GAMES`, `SEEDS`, `FIRST_SEED`, `PAIRS`, `H2H_PAIRS` and `PIN` override the defaults. The worker's equivalent is:
```bash
tideworker -experiment width=32,64 -exp-from 20525 -exp-games 50000 \
  -exp-seeds 3 -exp-first-seed 21 -exp-anchors 15105,13229,9000,11073 \
  -bench-pairs 1000 -exp-h2h-pairs 5000 -exp-out capacity-exp.json
```
