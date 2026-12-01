# Puzzle PR B: reserve attacks and hidden defenders

**What this is.** The first change chosen from the PR A puzzles. It widens what the learned attack head is offered and what it can see. It changes no rewards or game rules, and it trains nothing on puzzles. Measured on the owner's 379 natural puzzles (64 games recorded with `latest`).

## 1. What the owner's data showed
On the 245 capture puzzles that some plan wins in the engine, the trained policy (`latest`, greedy) was offered a winning attack at the target 71 times. **151 times the target was never offered.** Of those 151:

| Cause | Puzzles |
|---|---|
| The cheapest verified plan needs crew from the fixed 8-crew reserve | **105** |
| It fits only without the 4-crew safety margin | 15 |
| Specialist packaging | 13 |
| Other | 18 |

When it does launch at the target, it usually captures (7 of 12). Restraint is 42/42, but that's built in.

**A correction to PR A finding 5.** 337 puzzles look winnable in the static fight, but only 245 capture in the engine. PR A put the gap down to ships under way. Of the 92 puzzles where every statically winning plan fails in the engine:
- **71 have defending specialists the actor can't see.** Other players' specialists are hidden unless you have a signalman (R-SPEC-SIGNALMAN). The hidden ones were gunners, assayers, recruiters, wardens, boom keepers and others.
- **Ships under way matter less.** Across all 92, 12 have visible reinforcements on the way, 5 hidden ones, 9 a third player's attack arriving first and 6 the actor's own ship ahead. These overlap with the hidden specialists, and they account for part of the 21 puzzles with no hidden specialist.

So the policy's `def_specs/3` feature reads 0 at almost every enemy port, whether or not specialists defend it.

## 2. What changed (tactics revision 4)
1. **Reserve attacks.** After the usual attack options, learned tactics get up to 3 more per pick: attacks that no source can make while keeping its reserve, from the nearest source that can by committing some of it. Specialist packages come first, then crew alone. Crew held back for promised gifts is never used.
   - New feature `reserve/8`: how much reserve the option takes.
   - The hint never marks a reserve attack, and the usual options are unchanged, so a hint-only player plays the same game (tested).
2. **Hidden defenders.** New feature `def_hidden`: the target is a player's port whose specialists can't be seen (no signalman).
3. **Visible reinforcements.** Player targets are sized with the visible ships already sailing to them (the owner's, or gifts) that arrive first.
4. **Migration.** Revision-3 networks migrate with the two new features at zero weight. Their attack choices are unchanged on the usual options (tested).
5. **Diagnostics.**
   - Checks log `res_offered` (per game) and `res_taken`.
   - `tideworker -bench A:B -bench-no-reserve-a/-b` turns reserve attacks off for one side, to measure them with the same networks.

## 3. Puzzle coverage (same 379 puzzles, the policy with fresh networks, which play the hint)
Fresh networks are used because only the code changed and the trained weights aren't in this environment. Coverage measures what is offered, which the code decides.

| | Before | After |
|---|---|---|
| Winning attack offered at the target | 66 | **104** |
| Target offered, but no option wins | 18 | 20 |
| Target not offered | 161 | **121** |
| Solved (hint play) | 33 | 34 |
| Launches at targets | 70 | 69 |
| Restraint correct | 40/42 | 40/42 |

**The hint's own play barely moves** (34 vs 33 solved). The new options only matter once the networks learn to take them; that's what training measures.

**Why the remaining 121 aren't offered,** from traces:
- **74 need nearly all crew:** the plan fits only without the 4-crew margin. These are knife-edge plans, and the margin is a deliberate safety choice, especially with defenders hidden.
- **The rest** fall into three groups:
  - crew the policy already spent this check-in on rigs or defence;
  - targets allied by a pact (9);
  - targets that already have the actor's own ship on the way.

## 4. How to judge it
After training from the migrated networks:
1. **Watch the checks.**
   - `res_taken` should move away from its starting rate if reserve attacks pay.
   - `spec_lost` and the guard show the cost if they don't.
2. **Benchmark with the same networks:** `tideworker -bench latest:latest -bench-no-reserve-b`. A share above 50% means reserve attacks help the trained agents.
3. **Benchmark against the old anchors,** as usual: `-bench latest:13229` and `-bench latest:11073`.
4. **Re-run the puzzles** with `tidepuzzle evaluate -checkpoint latest` on the same `natural.jsonl`. "Solved when reachable" shows whether the networks take what is now offered.

## 5. What's not in this PR
- **Package trade-offs** (fewest specialists, least crew) and the 3-per-pick limit. They matter in constructed puzzles, little in real games (at most 3 eligible specialists at a port).
- **A learned safety margin.**
- **Anything trained on puzzles.**
