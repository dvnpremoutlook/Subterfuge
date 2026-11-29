# Spec-driven workflow

The spec is the source of truth. Code follows it, and tests prove the code
matches it.

```
spec/
  rules.md           numbered rules (R-AREA-N), the game's behaviour in prose
  specialists.json   the roster: names, roles, priorities and every number
  scenarios/*.json   executable examples; each lists the rule IDs it proves
  spec.go            embeds all of the above for the engine and the tests
```

## Changing the game

1. **Edit the spec first.** Change or add a rule in `rules.md`, or a specialist
   in `specialists.json` (with a matching `R-SPEC-<ID>` rule).
2. **Write a scenario** in `scenarios/` that pins the new behaviour down with
   numbers. Put the rule ID in its `rules` list.
3. **Run `go test ./...`.** The new scenario should fail.
4. **Change `engine/`** until it passes. Comment the code with the rule ID.

Changing only a number (for example a specialist's `kill` value) needs only
steps 1 and 3: the engine reads numbers from `specialists.json`, and the
scenarios that check that number will tell you what changed.

## Guards (in `conformance/`)

- `TestScenarios` runs every scenario.
- `TestRuleCoverage` fails if any rule has no scenario, and no Go test carries
  a `// covers: R-...` comment for it, or if a scenario cites a rule that
  doesn't exist.
- `TestRosterMatchesRules` fails if a specialist has no rule, or a rule has
  no specialist.
- At start-up the engine panics if it implements a specialist that the spec
  doesn't define.

## Scenario format

```jsonc
{
  "name": "spec_gunner",
  "rules": ["R-SPEC-GUNNER"],
  "players": 2,                       // default 2; every seat is passive
  "config": {"shield_recharge_h": 1e9},   // engine.Config overrides (JSON names)
  "map": {"w": 100, "h": 100},        // default 100x100, no wrap
  "ore": [0, 50],                     // starting ore per player
  "ports": [                          // id = index in this list
    {"x": 10, "y": 50, "kind": "reactor", "owner": 0, "crew": 10, "specs": ["gunner"]},
    {"x": 20, "y": 50, "kind": "reactor", "owner": 1, "crew": 12, "shield_on": false},
    {"x": 30, "y": 50, "kind": "shipyard"}            // no owner = dormant
  ],
  "orders": [                         // issued when the clock reaches "at"
    {"at": 0, "player": 0, "type": "launch", "src": 0, "target": 1, "crew": 10, "specs": ["gunner"]}
  ],
  "checks": [                         // run the clock to "at", then assert
    {"at": 6, "expect": {"ports": [{"id": 1, "owner": 0, "crew": 6, "specs": ["gunner"]}]}}
  ]
}
```

Things to know:

- **Defaults:** scenarios turn off map wrap and hiring. A port that has an
  owner starts with a full shield unless `shield` is given.
- **Order types:** `launch`, `intercept` (`ship`), `cancel` (`order`), `rig`,
  `shield` (`on`), `back`, `hire` (`kind`, or `"@0"` for the first open
  offer), `say` (`target`, -1 broadcasts; `text`), `propose` (`target`,
  `hours`, `text`), and `accept` / `reject` / `withdraw` (`pact`). Add `"reject": true` when the engine should refuse the order.
- **Expect keys:**
  - `ports`: owner, crew, shield, kind, specs, captives, spec_count
  - `players`: alive, ore, cap, rigs_built, backed, rig_cost, offers
  - `ships` (a count) and `ship_list` (alive, owner, crew, target_port, speed)
  - `events` (each listed event must match some logged event on the fields
    given) and `no_events` (event types that must not appear)
  - `result`, `running`, and `fog` (what one player can see)
  - `pacts` (id, status, broken_by) and `inbox` (player, count: messages
    that player can read)

**Timing:** the tick is 0.1 h and launches leave 10 minutes after the order,
so a ship ordered at t=0 departs at t=0.2. At speed 2 it covers 10 units in
5 h.
