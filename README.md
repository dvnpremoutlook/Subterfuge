# subsim: a headless Subterfuge-style simulator

A deterministic, pure-Python recreation of Subterfuge's core rules, built for
running bots and batch experiments on Linux. It has no graphics and no
networking. It is a fan reimplementation of the game mechanics and uses no
code or assets from the original.

Requirements: Python 3.10+. `matplotlib` is optional (only for `--render`),
and `pytest` is optional (only for the tests).

## Quick start

```bash
cd subterfuge-sim
python3 -m pytest -q                       # 13 rule tests
python3 -m subsim.run --games 100 \
    --bots greedy,greedy,greedy-aggro,greedy-miner,random,passive \
    --out results.csv --replay replay.jsonl --render final.png
python3 -m subsim.run --games 50 --set sub_speed=1.5 --set sonar_radius=30
```

`--workers N` runs games in parallel (the default is all cores). A 6-player
game takes about 0.5 s.

## What's implemented

| System | Status |
|---|---|
| Factories: 6 drillers every 8 h, stop at the driller cap | ✅ rulebook |
| Driller cap: Queen gives 150, each generator +50 | ✅ rulebook |
| Shields: weak 10 / strong 20, full recharge in 48 h, can be toggled | ✅ rulebook |
| 10-minute launch delay, orders can be cancelled before launch | ✅ rulebook |
| Combat: specialist → shield → driller → capture phases | ✅ rulebook |
| Head-on sub-vs-sub combat on the same route, plus intercept orders | ✅ |
| Gift subs, and gifts taken by enemy subs they meet | ✅ rulebook |
| Mines: 1 Np/day × outposts owned, per mine; lose 20% of Np when a mine is taken | ✅ rulebook |
| Win at 200 Np, last player standing, or timeout | ✅ |
| Queen: hire at 4 h then every 18 h; captured Queen = eliminated | ✅ rulebook |
| Funding: +2 drillers/cycle and +50 cap, needs a ≥20 Np lead | ✅ rulebook |
| Fog of war: sonar radius around your outposts | ✅ |
| Toroidal (wrapping) map | ✅ assumed |
| Specialists | ⚠️ only 3 example ones (Saboteur, Pilot, Engineer), not the real roster |
| Chat / diplomacy | ❌ not modelled |
| Domination mode | ❌ |

## Assumptions to calibrate (`subsim/config.py`)

The rulebook doesn't publish these, so they are guesses:

- `sub_speed`, `sonar_radius`, `area_per_player`, `dormant_per_player`
- `drill_costs`: 50, 100, 150… based on how many mines you've drilled
- `start_kinds`: the starting mix of factories and generators
- `shield_by_kind`: which outpost types get strong shields
- Full driller ties: the defender keeps the outpost; head-on subs both sink
- Head-on combat only happens between subs on the same route going opposite ways

With the defaults, bot games last about 14 days of game time, against 7–10
days for real games. Raising `sub_speed` or lowering `area_per_player`
shortens them.

## Writing a bot

```python
from subsim import Bot, Game

class MyBot(Bot):
    checkin_h = 3.0                      # how often it "opens the app"
    def act(self, obs, orders):
        for o in obs.mine():             # your outposts
            ...
        # obs.outposts[id]: kind, owner, drillers/shield (None outside sonar)
        # obs.subs: visible subs, their target and ETA
        # obs.neptunium, obs.drill_cost, obs.my_cap, obs.dist(a, b), obs.travel_h(a, b)
        # orders.launch(src, target, n, specialists=(), gift=False)
        # orders.intercept(src, sub_id, n); orders.drill(id); orders.shield(id, on)
        # orders.fund(player); orders.cancel(order_id)

result = Game([MyBot(), MyBot(), GreedyBot()], seed=1).run()
```

Add specialists by subclassing `Specialist` in `specialists.py`. There are
hooks for `combat_effect`, `speed_multiplier` and `shield_bonus`.

## Output

- `results.csv`: one row per game, with winner, reason, hours, and each
  player's Np and outpost count.
- `replay.jsonl`: a meta line, then hourly snapshots (outposts, subs, player
  stats), then every event (launch, combat, capture, drill, hire, eliminated…).
