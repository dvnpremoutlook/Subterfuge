# Tidebound rules specification

This file is the source of truth for the game rules. Every rule has an ID in
the form **R-AREA-N**. The code in `engine/` implements these rules, and every
rule must be covered by at least one scenario in `spec/scenarios/` or by a Go
test that carries a `// covers: R-...` comment. `go test ./...` fails if a
rule is uncovered (see `spec/README.md` for the workflow).

Numbers written in `code` are defaults from `engine.Config` or from the
specialist's `params` in `spec/specialists.json`; the rule refers to the
configured value, not the literal number.

## Glossary

| Term | Meaning |
|---|---|
| Port | A fixed location on the map. Kinds: **shipyard**, **reactor**, **rig**. |
| Dormant port | A port with no owner. |
| Crew | The unit that garrisons ports and travels on ships. |
| Ship | A vessel carrying crew and/or specialists between ports. |
| Ore | The victory resource. |
| Specialist | A unique unit with a special ability. |
| Free specialist | A specialist that is not a captive. Only free specialists act. |
| Commodore | Each player's leader specialist. |
| Backing | One player sponsoring another (economic boost). |
| Pact | A peace agreement between two players (R-PACT-1). |
| Partner | The other party of an active pact. |

## Time

- **R-TIME-1** Time is measured in hours from 0. The engine advances in fixed
  ticks of `tick_h` (0.1 h). Each tick runs, in order: bot check-ins, due
  launches, ship transit (arrivals and encounters in exact time order), the
  economy (shields, production, ore), the clock advance, hiring, backing
  refresh, pact upkeep (R-PACT-1, R-PACT-3), and the end-of-game check.
- **R-TIME-2** The game is deterministic: the same seed, bots and config give
  an identical result.

## Map

- **R-MAP-1** The map is a W×H rectangle with W = H = √(`area_per_player` × players).
  When `wrap` is on (default) the map is toroidal and every distance is the
  shortest wrapped distance.
- **R-MAP-2** Each player starts with `start_ports` (5) ports clustered
  together, of kinds `start_kinds` (shipyard ×3, reactor ×2). The first holds
  the Commodore and no crew; the next `start_garrisons` (4) hold `start_crew`
  (40) crew each. `dormant_per_player` × players dormant ports fill the rest
  of the map, no two ports closer than 4 units.
- **R-MAP-3** Starting ports begin with full shields. Dormant ports have no
  crew and no shield.

## Production and capacity

- **R-PROD-1** Every `shipyard_period_h` (8 h) each owned shipyard produces
  `shipyard_batch` (6) crew, but only if the owner's total crew (in ports and on
  ships) is below their crew cap. A batch is added whole, even if that takes
  the total past the cap.
- **R-PROD-2** A port's production timer restarts when it changes owner.
  Ports of eliminated players produce nothing.
- **R-CAP-1** A player's crew cap is `base_cap` (150), plus `reactor_cap` (50)
  per reactor owned, plus the backing bonus (R-BACK-1), plus specialist
  bonuses.

## Shields

- **R-SHIELD-1** Each port has a maximum shield: `strong_shield` (20) for
  reactors, `weak_shield` (10) for shipyards and rigs, plus specialist bonuses.
- **R-SHIELD-2** An owned port whose shield is on recharges at
  max ÷ `shield_recharge_h` (48 h) per hour, up to its maximum.
- **R-SHIELD-3** The owner can switch a port's shield off and on. A shield
  that is off neither absorbs attackers nor recharges; it keeps its value.
- **R-SHIELD-4** A dormant port captured by a ship starts with a shield of 0.

## Orders and launching

- **R-LAUNCH-1** A launch order sends a ship from a port you own after
  `launch_delay_h` (10 min). At launch the crew is clamped to what the port
  holds then; the launch is skipped if the port is no longer yours, or if it
  would carry neither crew nor specialists.
- **R-LAUNCH-2** An order can be cancelled until it launches.
- **R-LAUNCH-3** A ship cannot target its own source port, and a gift cannot
  target a dormant port. Such orders are rejected.

## Movement

- **R-MOVE-1** Ships travel in a straight line at `ship_speed` (2 units/h)
  times the ship's speed multiplier. When several speed effects aboard a ship
  apply, only the largest counts; global and area effects then multiply it.

## Arrival

- **R-ARRIVE-1** A ship arriving at a port its owner holds adds its crew and
  specialists to the port.
- **R-ARRIVE-2** A ship arriving at a dormant port captures it, garrisoning it
  with the ship's crew and specialists.
- **R-ARRIVE-3** A ship arriving at an enemy port fights it (R-COMBAT-1). The
  ship's specialists land at the port whatever the outcome.

## Combat

- **R-COMBAT-1** Combat runs in four phases: specialists, shield, crew,
  capture.
- **R-COMBAT-2** Specialist phase: specialists with a combat action act in
  ascending priority. Specialists with equal priority act simultaneously:
  each computes its effect from the state before that priority group.
- **R-COMBAT-3** Shield phase (only when a ship attacks a port whose shield is
  on): each whole shield point absorbs one attacking crew, destroying both.
- **R-COMBAT-4** Crew phase: the side with fewer crew loses all of them; the
  winner keeps the difference.
- **R-COMBAT-5** If crew are tied, a side with free specialists wins with 0
  crew against a side without. Otherwise, at a port the defender wins with 0
  crew; between ships both sink and their free specialists go to their
  owners' nearest ports.
- **R-COMBAT-6** Capture phase: the loser's free specialists become captives
  of the winner. In a port fight, captives stay at the port (whoever holds
  it). After a
  ship-versus-ship fight, captives are taken to the winner's nearest port.
- **R-COMBAT-7** Captives have no effects and cannot be launched.
- **R-COMBAT-8** When a port changes hands, captives held there pass to the
  new owner; captives whose original owner is the new owner are freed.

## Ship encounters

- **R-SHIP-1** Two enemy ships travelling the same route in opposite
  directions meet head-on and fight without shields.
- **R-SHIP-2** An intercept order launches a ship at a visible enemy ship and
  chases it. On contact they fight. A winning interceptor returns to its
  owner's nearest port. If the target disappears, the interceptor turns back
  home.

## Gifts

- **R-GIFT-1** A gift ship arriving at another player's port joins that
  player: its crew and specialists (except a Commodore) become theirs.
- **R-GIFT-2** A gift ship that meets an enemy ship is taken over without a
  fight and heads to its new owner's nearest port. Two gift ships pass each
  other.

## Ore and rigs

- **R-ORE-1** Each rig pays its owner once every `rig_payout_h` (24 h) after it
  was built or captured. The payout is one ore per port the owner holds.
- **R-ORE-2** A player can convert a non-rig port they own into a rig. It costs
  crew taken from that port: `rig_costs` (50, 100, 150, 200, 250, 300) by the
  number of rigs that player has built so far, then +`rig_cost_step` (50) for
  each further rig.
- **R-ORE-3** When a rig is captured, its previous owner loses
  `rig_loss_fraction` (20%) of their ore.

## Hiring

- **R-HIRE-1** A player hires at `first_hire_h` (4 h) and then every
  `hire_period_h` (18 h), only while their Commodore is free and at a port they
  own (otherwise the hire waits). Each hire offers `hire_offers` (3) distinct
  random hireable specialists; the player picks one or none. The new
  specialist appears at the Commodore's port. An unanswered offer is replaced
  by the next one.

## Elimination and backing

- **R-ELIM-1** A player whose Commodore is captured is eliminated.
- **R-ELIM-2** A player with no ports and no ships is eliminated.
- **R-ELIM-3** An eliminated player's pending orders are dropped and their
  backing ends. Their ports keep their owner but stop producing.
- **R-BACK-1** A player may back another if they have at least
  `backing_gap` (20) more ore. The backed player gets +`backing_batch_bonus` (2)
  crew per shipyard batch and +`backing_cap_bonus` (50) crew cap. Backing is
  re-checked every tick and lapses as soon as the gap closes.

## Diplomacy

- **R-MSG-1** An alive player can send a text message to another alive
  player, or broadcast it to everyone. Text longer than `max_message_chars`
  (320) is cut to that length; this also applies to the text attached to pact
  proposals, answers and withdrawals. Messages arrive at once. A message is
  seen only by its sender and its recipient (every player for a broadcast).
- **R-MSG-2** A message to yourself, to an eliminated player or to an unknown
  player is rejected, as is any message from an eliminated player.
- **R-MSG-3** A player may send at most `message_budget` (10) text messages in
  any `message_window_h` (24 h); further text messages are rejected (a
  broadcast counts once). Pact proposals, answers and withdrawals do not count.
- **R-PACT-1** A player can propose a peace pact to another alive player,
  lasting `hours` (more than 0, at most `max_pact_h`, 168). The proposal
  carries an optional message. A player cannot make a second proposal to the
  same player while the first is still open. Only the other player can accept
  or reject it,
  and only within `proposal_ttl_h` (24 h); after that it expires. An accepted
  pact is active at once and ends when its duration runs out. A pact and its
  messages are seen only by its two parties.
- **R-PACT-2** A party breaks an active pact when one of its ships, ordered
  while the pact was active, arrives to attack a port its partner already held
  when the order was given, or catches a ship of its partner that it was sent
  to intercept. The pact ends at once, recorded as broken by that party, and
  the fight goes ahead. Other fights between partners (ships ordered before
  the pact, ports that changed hands on the way, head-on meetings, gift
  take-overs) are not breaches and leave the pact standing.
- **R-PACT-3** Either party can withdraw from an active pact. It stays active
  for `pact_notice_h` (6 h) more, then ends. A pact also ends when either
  party is eliminated. A pending proposal ends when either player is
  eliminated.
- **R-PACT-4** When `binding_pacts` is on (off by default) the engine enforces
  active pacts: launches against a partner's port and intercepts of a
  partner's ship are rejected; a ship that arrives at a partner's port, or
  catches a partner's ship it was chasing, turns back to its owner's nearest
  port without fighting; and partners' ships meeting head-on pass each other.
- **R-PACT-5** A player may be in at most `max_pacts` (2) active pacts at once
  (0 = no limit); a pact under notice still counts until it ends. Accepting a
  proposal is rejected while either party is at the limit, and the proposal
  stays open until it expires, so it can still be accepted once a pact ends.
  Proposing is always allowed.

## Victory

- **R-WIN-1** The first alive player to reach `victory_ore` (200) wins; if
  several do in the same tick, the one with most ore wins, ties to the lowest
  player number.
- **R-WIN-2** The last player standing wins.
- **R-WIN-3** At `max_hours` (504 h) the alive player with most ore wins.

## Fog of war

- **R-FOG-1** Every player sees all port positions, kinds and owners, and all
  players' ore. Crew, shields and ships are visible only within a port's sonar
  radius (`sonar_radius`, 25 units, plus bonuses) of a port you own. You see
  only your own specialists, unless a rule says otherwise.

## Specialists

- **R-SPEC-0** Specialists act only while free and on their owner's side.
  Unless a rule says it stacks, several copies of the same specialist in the
  same place act as one. Specialists in the combat phase always stack: each
  copy acts. A "global" specialist works from any port or ship its owner holds.

### Leader

- **R-SPEC-COMMODORE** The Commodore cannot be hired. It hires new
  specialists (R-HIRE-1), and its capture eliminates its owner (R-ELIM-1). It
  has no combat effect.

### Combat

- **R-SPEC-GUNNER** Combat, priority 20: destroys `kill` (8) enemy crew.
- **R-SPEC-BOARDING_MASTER** After the crew phase, if its side won, its side
  gains crew equal to `frac` (25%) of the crew the enemy lost in the crew
  phase, rounded down, at most `max` (10).
- **R-SPEC-BOSUN** Combat, priority 40: its side gains `frac` (25%) of its own
  current crew, rounded down, at most `max` (15).
- **R-SPEC-BREACHER** When attacking a port, each attacking crew destroys
  `per_crew` (2) shield points instead of 1 in the shield phase.
- **R-SPEC-FIRESHIP** Combat, priority 5: destroys `frac` (50%) of the enemy
  crew, rounded down, at most `max` (30). The Fireship is destroyed.
- **R-SPEC-MARINE** Its side's crew cannot be destroyed or removed by enemy
  specialists.
- **R-SPEC-WARDEN** If the port it defends is captured, its owner's free
  specialists there (except the Commodore) escape to the owner's nearest
  other port instead of being captured.

### Movement

- **R-SPEC-WINDCALLER** Aboard: the ship moves at ×`speed` (1.4).
- **R-SPEC-CARTOGRAPHER** Global: all its owner's ships move at ×`speed`
  (1.15).
- **R-SPEC-COURIER** Aboard: the ship moves at ×`speed` (2.0) while heading to
  a port its owner holds.
- **R-SPEC-TIDEWRIGHT** Aboard: the ship never fights or meets other ships
  (no head-on fights, no interceptions, no gift takeovers).

### Economy

- **R-SPEC-SHIPWRIGHT** At a shipyard: +`bonus` (3) crew per batch. Stacks.
- **R-SPEC-QUARTERMASTER** Global: +`cap` (40) crew cap. Stacks.
- **R-SPEC-PROSPECTOR** Global: rigs cost ×`cost_mult` (0.75) crew, rounded
  down.
- **R-SPEC-ASSAYER** At a rig: each payout of that rig gives +`ore` (3) ore.
  Stacks.
- **R-SPEC-RECRUITER** At a reactor or rig: that port produces `crew` (3) crew
  every `shipyard_period_h`, under the same cap rule as shipyards. Stacks.
- **R-SPEC-RANSOMER** Global: its owner gains `ore` (10) ore for each enemy
  specialist they capture.

### Defense

- **R-SPEC-MASON** At a port: +`shield` (10) maximum shield. Stacks.
- **R-SPEC-LAMPLIGHTER** Global: its owner's shields recharge ×`recharge_mult`
  (2) faster.
- **R-SPEC-BOOM_KEEPER** At a port: enemy ships within `radius` (12) units of
  that port move at ×`speed` (0.5).

### Intelligence

- **R-SPEC-LOOKOUT** At a port: that port's sonar radius is +`sonar` (15).
- **R-SPEC-SIGNALMAN** Global: +`sonar` (5) sonar radius at every port its
  owner holds, and its owner sees the kinds of enemy specialists at ports
  within sonar.
- **R-SPEC-SMOKE_RUNNER** Aboard: enemies see the ship only within
  `reveal_radius` (8) units of one of their ports.

### Subversion

- **R-SPEC-AGITATOR** Combat, priority 1, only when attacking a port: halves
  the port's shield (rounded down), and `frac` (10%) of the defending crew,
  rounded down and at most `max` (10), desert and are removed.
