# Handoff: teach the agents to use specialists

**What this is.** A self-contained brief for an engineer or another AI that has **no access to the repository**. It covers the game, the agent architecture, the exact problem with code excerpts, the rules you must respect, the decisions already made with the project owner, and a step-by-step plan.

**Project.**
- Tidebound, a deterministic real-time naval strategy game with diplomacy, written in Go.
- Repository `dvnpremoutlook/Subterfuge`; Go module `tidebound`.
- UI in SvelteKit with Bun and Tailwind, backed by Postgres.
- Ten AI agents play each other and learn by self-play reinforcement learning. Training is CPU only and runs on the owner's desktop.

**The problem in one paragraph.** Each player periodically hires "specialists": units with special effects in combat, movement, economy, defence and intelligence. The agents hire them almost blindly. Their hiring decision sees only the specialist's name, the number of ports they hold and the time of the game. Worse, **no specialist ever moves after it is hired**. Every order the AI sends passes an empty specialist list, so all specialists pile up at the home port for the whole game. About a quarter of specialist types can never have any effect, and most of the rest work only by luck. The goal is to let the agents use specialists properly and learn which ones help, **without rewarding specialist use directly**.

---

## 1. The game, as much as you need

### 1.1 Map, ports and crew
- **Map.** A 2-D map of **ports**. Kinds are plain, **shipyard** (produces crew in batches), **reactor** (raises crew cap) and **rig** (pays ore).
- **Ownership.** Each port is owned by a player or is dormant (unowned).
- **Crew.** Ports hold **crew**, the units of force. A player's total crew is limited by a **crew cap**.
- **Ships.** A player sends crew from a port as a **ship** (a "sub") to another port. Rules:
  - **R-MOVE-1.** Ships travel in a straight line at 2 units/h times the ship's speed multiplier.
  - **Launch delay.** Orders are queued and launch after a short delay (`LaunchDelayH`).
  - **R-ARRIVE-1.** Arriving at your own port adds the crew and specialists to it.
  - **R-ARRIVE-2.** Arriving at a dormant port captures it, with the crew and specialists as garrison.
  - **R-ARRIVE-3.** Arriving at an enemy port means a fight. *The ship's specialists land at the port whatever the outcome.*
  - **Gifts.** A ship can be a gift to another player.
  - **Interception.** A ship can be sent at another ship to intercept it.
- **Shields** absorb attackers: one shield point destroys one attacking crew. They recharge over time.
- **Ore.** Rigs pay ore every 24 h: one ore per port the owner holds (R-ORE-1). Converting a port into a rig costs crew (R-ORE-2).
- **Winning.** Reach the ore target (R-WIN-1), be the last player standing (R-WIN-2), or hold the most ore when time runs out (R-WIN-3).
- **Elimination.** You are eliminated if your **Commodore** is captured (R-ELIM-1), or if you have no ports and no ships (R-ELIM-2).
- **Fog of war.** You see enemy ports and ships only within sonar range of your own ports.
- **Diplomacy.** Players message each other and make **pacts**, at most 2 each. Breaking a pact is a betrayal and goes on the player's record. This is handled by a separate network and is not part of this task.

### 1.2 Combat (rules verbatim, `spec/rules.md`)
- **R-COMBAT-1** Combat runs in four phases: specialists, shield, crew, capture.
- **R-COMBAT-2** Specialist phase: specialists with a combat action act in ascending priority. Specialists with equal priority act simultaneously: each computes its effect from the state before that priority group.
- **R-COMBAT-3** Shield phase (only when a ship attacks a port whose shield is on): each whole shield point absorbs one attacking crew, destroying both.
- **R-COMBAT-4** Crew phase: the side with fewer crew loses all of them; the winner keeps the difference.
- **R-COMBAT-5** If crew are tied, a side with free specialists wins with 0 crew against a side without. Otherwise, at a port the defender wins with 0 crew; between ships both sink and their free specialists go to their owners' nearest ports.
- **R-COMBAT-6** Capture phase: the loser's free specialists become captives of the winner. In a port fight, captives stay at the port (whoever holds it). After a ship-versus-ship fight, captives are taken to the winner's nearest port.
- **R-COMBAT-7** Captives have no effects and cannot be launched.
- **R-COMBAT-8** When a port changes hands, captives held there pass to the new owner; captives whose original owner is the new owner are freed.

> ⚠️ **Risk to model.** A specialist sent with an attack that **loses** is **captured** (R-COMBAT-6). If the Commodore is captured, its owner is **eliminated**. Sending specialists is therefore a real trade-off, which is exactly what a network should learn. The Commodore must never ride along by default.

### 1.3 Hiring (verbatim)
- **R-HIRE-1** A player hires at `first_hire_h` (4 h) and then every `hire_period_h` (18 h), only while their Commodore is free and at a port they own (otherwise the hire waits). Each hire offers `hire_offers` (3) distinct random hireable specialists; the player picks one or none. The new specialist appears at the Commodore's port. An unanswered offer is replaced by the next one.
- **R-SPEC-0** Specialists act only while free and on their owner's side. Unless a rule says it stacks, several copies of the same specialist in the same place act as one. Specialists in the combat phase always stack: each copy acts. A "global" specialist works from any port or ship its owner holds.
- **R-SPEC-COMMODORE** The Commodore cannot be hired. It hires new specialists (R-HIRE-1), and its capture eliminates its owner (R-ELIM-1). It has no combat effect.

A game of about 300 h gives each player roughly 16 hires.

### 1.4 The 24 hireable specialists (rules and parameters)

| Specialist | Effect | Where it must be | Stacks |
|---|---|---|---|
| **gunner** | Combat priority 20: destroys 8 enemy crew | in the fight (port defence or aboard an attacking ship) | yes (combat) |
| **boarding_master** | After the crew phase, if its side won: gains 25% of enemy crew lost in that phase (max 10) | in the fight | yes |
| **bosun** | Combat priority 40: its side gains 25% of its own crew (max 15) | in the fight | yes |
| **breacher** | Attacking a port: each attacking crew destroys 2 shield points, not 1 | **aboard a ship attacking a port** | – |
| **fireship** | Combat priority 5: destroys 50% of enemy crew (max 30), then is destroyed | in the fight | yes |
| **marine** | Its side's crew can't be destroyed or removed by enemy specialists | in the fight | – |
| **warden** | If its port is captured, the owner's free specialists there escape to the nearest own port | at a port | – |
| **agitator** | Combat priority 1, **only when attacking a port**: halves the port's shield; 10% of defenders (max 10) desert | **aboard an attacking ship** | yes |
| **windcaller** | Aboard: ship moves ×1.4 | **aboard** | largest aboard counts |
| **cartographer** | Global: all own ships ×1.15 speed | anywhere | – |
| **courier** | Aboard: ×2.0 speed while heading to an own port | **aboard** | – |
| **tidewright** | Aboard: the ship never fights or meets other ships (no interceptions, no head-on fights, no gift takeovers) | **aboard** | – |
| **smoke_runner** | Aboard: enemies see the ship only within 8 units of one of their ports | **aboard** | – |
| **shipwright** | At a shipyard: +3 crew per batch | **at a shipyard** | yes |
| **quartermaster** | Global: +40 crew cap | anywhere | yes |
| **prospector** | Global: rigs cost ×0.75 crew | anywhere | – |
| **assayer** | At a rig: +3 ore per payout | **at a rig** | yes |
| **recruiter** | At a reactor or rig: 3 crew every shipyard period | **at a reactor or rig** | yes |
| **ransomer** | Global: +10 ore per enemy specialist captured | anywhere | – |
| **mason** | At a port: +10 max shield | at a port | yes |
| **lamplighter** | Global: shields recharge ×2 | anywhere | – |
| **boom_keeper** | At a port: enemy ships within 12 units move ×0.5 | at a port | – |
| **lookout** | At a port: +15 sonar radius | at a port | – |
| **signalman** | Global: +5 sonar at every own port; reveals enemy specialist kinds within sonar | anywhere | – |

The data lives in `spec/specialists.json`, for example `{"id":"gunner","role":"combat","priority":20,"scope":"combat","params":{"kill":8}}`. Kind constants are in `engine/specialists.go` (`engine.SpGunner = "gunner"` and so on), and `engine.Hireable()` returns the 24 kinds, sorted.

### 1.5 Engine API you'll use (Go, `engine/`)

```go
// observation.go – what a player sees each check-in
type SpecView struct { ID int; Kind string; Owner int; Captive bool }
type PortView struct {
    ID int; X, Y float64; Kind Kind; Owner int; Visible bool
    Crew int; Shield, MaxShield float64; ShieldOn bool; Sonar float64
    Specs []SpecView            // specialists at this port (own ports: always visible)
}
type ShipView struct {
    ID, Owner int; X, Y float64; Crew int; Gift bool
    TargetPort, TargetShip int; ETA, Speed float64
    Specs []SpecView            // specialists aboard (if visible)
}
type Observation struct {
    T float64; Me int; Ports []PortView; Ships []ShipView; Players []PlayerView
    Cap, TotalCrew, RigCost int; ShipSpeed float64
    Offers []string             // current hire offer (kinds)
    Pending []pendingLaunch     // my queued launches
    NextHire float64
    // ...
}
func (o *Observation) Mine() []PortView           // my ports
func (o *Observation) Dist(a, b int) float64       // port-to-port distance
func (o *Observation) TravelH(a, b int) float64    // base travel hours

// engine.go – orders
func (o *Orders) Launch(src, target, crew int, specIDs []int, gift bool) int   // 0 = rejected
func (o *Orders) Intercept(src, shipID, crew int, specIDs []int) int
```

When a launch executes (`launchPending` in `engine/engine.go`), it takes `min(crew, port crew)` crew plus every **free** specialist at the source whose ID is in `specIDs` and is owned by the launcher. **A launch with 0 crew and at least one specialist is allowed**: the specialists sail alone. Such a ship is fragile, because a ship with 0 crew loses any fight unless R-COMBAT-5 applies. The tidewright makes a ship un-interceptable.

**The engine is deterministic and the rules must not change for this task.** Golden-game fingerprints in the tests must stay identical for games without learning agents. Moving specialists is already legal; only the AI needs to change.

---

## 2. The agents

### 2.1 Layout
- **Agents.** Ten agents, `agent-1` … `agent-10`. Each owns **two small neural networks**, one tactics and one diplomacy, so there are 20 models in total, named `tactics/agent-N` and `diplomacy/agent-N`.
- **Implementation.** Pure Go, CPU only. The networks are tiny (hidden width 32).
- **Wrapper.** An agent is a `diplomat.Agent` (package `diplomat/`) that wraps:
  - a diplomacy brain (`diplomat.NetBrain`, with heads `answer`, `propose`, `partner` and `stance`);
  - a **tactics policy**, `policy.Policy` (package `policy/`): a hand-written bot whose key decisions are delegated to the tactics network through the `policy.Learner` interface.
- **What stays hand-written.** **Defence** (reinforcing threatened ports) and everything else without a head.

### 2.2 The network (`learner/net.go`)
- **Heads.** A model is a list of **heads**. Each head scores every option of a decision with:
  ```
  score(x) = lin·x + out·tanh(W·x + b)        // x = option feature vector, W is [32][len(x)]
  ```
  It then samples with a softmax over the options. During evaluation it takes the most likely option instead (`Greedy`), and played games use temperature 0.3.
- **The hint.** Every head's features include a `"heuristic"` flag that marks the option the hand-written policy would choose. A fresh network sets `lin[heuristic] = 3` and `out = 0`, so it **starts by imitating the hand-written choice** and learns corrections from there.
- **Value heads.** Each head has a value head (same shape) that predicts the decision's outcome from the mean of its options' features. It is used as a baseline.
- **Specs.**
  ```go
  type Spec struct { Model string; Heads []HeadDef; Init map[string]float64; Rev int }
  type HeadDef struct { Name string; Features []string }
  func TacticsSpec() Spec   // one head per policy.Head, features from policy.FeatureNamesOf(h); Rev 0 today
  func (s Spec) ForAgent(agent string) Spec   // "tactics" -> "tactics/agent-3"
  ```
- **Revisions.** `Rev` is the spec revision. A stored network whose `Rev` differs, or whose head count or feature counts differ, is incompatible (`Net.Compatible`). The trainer then **restarts it fresh from the hint** and keeps the version count. **If you change any head's inputs, bump `TacticsSpec().Rev` to 1.** The diplomacy spec did the same at Rev 1.
- **Sampler and recording.** `learner.Sampler` implements `policy.Learner` (`Pick(h Head, options [][]float64) int`). It records every decision that has more than one option, as (head, options, chosen, probability), for training.

### 2.3 The tactics heads today (`policy/learner.go`, `policy/policy.go`)

```go
type Head int
const (
    HeadAttack Head = iota // which port to send crew at next, or stop
    HeadRig                // build a rig now, save crew for one, or neither
    HeadHire               // which offered specialist to hire, or none
    NumHeads
)
var HeadNames = []string{"attack", "rig", "hire"}

type Learner interface { Pick(h Head, options [][]float64) int }

// attack features (one vector per candidate target + a final "noop" option)
var FeatureNames = []string{"bias", "need/50", "travel_h/24", "dormant", "rig", "reactor", "owner_is_leader",
    "owner_ore/victory", "my_ore/victory", "heuristic_rank/k", "spare_crew/50", "heuristic",
    "partner", "trust", "fear", "hostility", "betray", "owner_ports/my_ports", "hour/max_h", "noop"}

var RigFeatureNames = []string{"bias", "build", "save", "noop", "heuristic", "shipyard", "reactor",
    "avail/100", "rig_cost/100", "rigs/5", "my_ports/20", "my_ore/victory", "hour/max_h", "threat/50", "cap_slack/100"}

hireFixed        = []string{"bias", "none", "heuristic", "my_ports/20", "hour/max_h"}
HireFeatureNames = append(hireFixed, engine.Hireable()...)   // + one-hot of the 24 kinds

func FeatureCount(h Head) int; func FeatureNamesOf(h Head) []string   // add new heads here
```

`TacticsSpec()` loops over `policy.Head(0) … NumHeads-1`, so **adding a head constant, its name and its feature names automatically adds it to the network**.

### 2.4 Training (`learner/train.go`, `arena/`)
- **Self-play.** `arena.SelfPlay` plays batches of 32 ten-player games in parallel. About 80% of seats use the agent's current networks and learn; about 20% use a past version from a league and don't learn.
- **Algorithm.** PPO-clip with 3 epochs and learning rate 3e-3, with an entropy bonus only for near-certain heads (an "entropy floor").
- **Advantage.** Each decision's advantage is (the seat's reward, z-scored against its table) minus the value head's estimate.
- **Reward: finishing place only** (`arena/reward.go`):

  | Place | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 |
  |---|---|---|---|---|---|---|---|---|---|---|
  | Reward | +1 | +0.6 | +0.4 | +0.2 | +0.1 | −0.1 | −0.2 | −0.4 | −0.6 | −1 |

  The winner is 1st, then players still alive by ports held, then eliminated players (later knock-outs ranked higher). Ore never counts directly.
- **Speed.** About 100k games an hour on a desktop CPU. Any change must keep the per-decision cost small: no search, no rollouts.
- **Checks.** Every 25 updates, training plays check games against untrained networks, against the networks as the run started (`win_vs_run_start`) and against recent versions. Results are stored in the Postgres `evals` table and shown on the UI's Learning page (`ui/src/routes/learning/+page.svelte`).

---

## 3. The problem, with evidence

### 3.1 Specialists never move
Every launch in the AI passes `nil` as `specIDs`:

```go
// policy/policy.go — defence (step 1 of Act)
o.Launch(src, p.ID, send, nil, false)
// policy/policy.go — heuristic attacks (non-learning path)
if o.Launch(src, t.id, t.need, nil, false) != 0 { ... }
// policy/policy.go — learned attacks, in (*Policy).choose
if o.Launch(c.Src, c.Port, c.Need, nil, false) != 0 { ... }
// policy/learner.go — stockpiling crew for a rig
o.Launch(src, site, send, nil, false)
// bots/bots.go — the simple bots (not used in training) do the same
```

The Commodore is never launched either, so every hired specialist stays at the home port for the whole game.

| Group | Effect today |
|---|---|
| Aboard only (windcaller, courier, tidewright, smoke_runner) | **never** takes effect |
| Attacking only (breacher, agitator) | **never** takes effect |
| Combat (gunner, bosun, fireship, marine, boarding_master) | only when the home port is attacked |
| Port-kind economy (shipwright, assayer, recruiter) | only if the home port happens to be a shipyard, rig, or reactor/rig |
| Port-local defence and intel (mason, lookout, boom_keeper, warden) | home port only |
| Global (quartermaster, cartographer, prospector, lamplighter, signalman, ransomer) | ✅ always works |

### 3.2 The hire head is nearly blind

```go
// policy/learner.go
func (b *Policy) learnHire(offers []string) string {
    heur := b.G.ChooseHire(offers, b.rng)              // hand-written choice
    // per offer: bias=1, heuristic=(o==heur), my_ports/20, hour/max_h, one-hot(kind)
    // plus a "none" option
    i := b.Learner.Pick(HeadHire, opts)
    ...
}

// policy/genome.go — the hint: a fixed favourites list, highest weight wins
prefs := []string{quartermaster, shipwright, gunner, mason, bosun, prospector, lookout, windcaller}
func (g *Genome) ChooseHire(offers []string, rng *rand.Rand) string  // best weight, else random
```

The network can therefore learn only a fixed value per kind, slightly shifted by the number of ports and the time of the game. It cannot see any of these:
- how many of this kind it already has (non-stacking duplicates are wasted);
- whether it owns a shipyard, rig or reactor where an economy specialist could work;
- threat, spare crew cap, or whether it is attacking or defending;
- whether the specialist could even take effect (see 3.1);
- what enemies have.

The hint is also poor: it picks a shipwright even with no shipyards.

### 3.3 Weak credit
The reward arrives once per game and is spread over several hundred decisions per seat, of which only about 16 are hires. A hire that can never take effect produces no signal except "avoid this kind".

---

## 4. Decisions already made (do not reverse)

1. **No scripted players in training.** All 10 seats are learning agents.
2. **Keep the hints.** Every new head must include a `"heuristic"` feature that marks a sensible hand-written choice, so fresh networks start competent.
3. **No reward shaping for specialists.** Don't reward hiring, carrying or using them. The reward stays finishing place only. The fix is to make specialists *usable* and *visible to the network* and let place reward decide.
4. **No game rule changes.** If one ever seems necessary, it must update `spec/rules.md`, the conformance scenarios and the golden fingerprints together, and the owner must agree first.
5. **Determinism.** Use only the policy's own `b.rng` for randomness. Never iterate a Go map where the order affects decisions; sort the keys first.
6. **Stay local.** No cloud services. An optional LLM only writes chat.
7. **Per-agent networks.** Bumping `TacticsSpec().Rev` resets all ten tactics networks once to the hint (logged by the worker; versions keep counting). Diplomacy networks are unaffected.
8. **Performance.** Keep it cheap: a few extra small decisions per check-in is fine, but per-ship search or rollouts are not.

---

## 5. Plan

### Step 1. New head `escort`: which specialists ride with a launch
- **Where.** Add `HeadEscort` (named `"escort"`) to `policy.Head`, before `NumHeads`.
- **When.** Whenever the policy launches an **attack** (in `choose`, and in the heuristic attack loop) or a **reinforcement** (defence and stockpiling) from a port that holds free own specialists:
  - Ask the head once per free specialist at the source: **go** or **stay**. That gives 2 options; recording happens automatically because there are more than one.
  - Collect the IDs to go and pass them as `specIDs`.
  - **The Commodore always stays.** Don't even ask, which keeps it out of the training data.
- **Features per option.** Each option is the same situation vector plus a one-hot of `go`/`stay` and the `heuristic` flag. Suggested features:
  - `bias`, `go`, `stay`, `heuristic`;
  - one-hot of the specialist's kind (24);
  - launch type: `attack_port`, `attack_dormant`, `reinforce_own`;
  - `crew_sent/50`, `target_defence/50` (crew plus shield as seen), `margin/50` (crew sent minus target defence);
  - `src_threat/50` (enemy crew inbound to the source), `src_left/50` (crew left behind), `src_is_home` (the Commodore is here);
  - `src_kind_shipyard`, `src_kind_rig`, `src_kind_reactor` (does it work where it is?), and `target_kind_*` the same way (would it work where it goes?);
  - `travel_h/24`, `hour/max_h`.
- **Hint** (`heuristic = 1` on the matching option):
  - Combat specialists (gunner, bosun, fireship, marine, boarding_master) and attacking specialists (breacher, agitator) **go** on attacks on enemy ports when the margin is positive. They stay when the source is under threat.
  - Aboard specialists (windcaller, courier, tidewright, smoke_runner) **go** with the largest attack this check-in. Courier goes on reinforcements, since it works only towards own ports.
  - Port-kind economy specialists **go** only if the target is an own or dormant port of the right kind and the source is not.
  - Global specialists, mason, lookout, boom_keeper and warden **stay**.
- **Notes.**
  - Specialists landing at a dormant or enemy port stay there whatever the outcome (R-ARRIVE-2/3), and they are captured if the attack loses.
  - Make sure the policy doesn't send the same specialist twice in one check-in: track the IDs already sent.

### Step 2. Move economy specialists to where they work
- **When.** Once per check-in, for each free own shipwright, assayer or recruiter at a port where it **doesn't** work, consider moving it to the nearest own port where it would work.
- **How.** A launch with **0 crew** and just that specialist's ID, or a small escort if enemies are near.
- **Decision.** Either a new head `place` (options: stay, or move to each of up to 3 nearest valid own ports) or a simple hinted rule. A head is preferred, so the network can learn when it's worth the risk.
  - Features: kind one-hot, whether it works now, whether it works at the target, `travel_h/24`, the threat along the way or at the target, and `heuristic`.
  - Hint: move to the nearest valid port if it is reasonably safe.
- **Also cover.** Sending mason, lookout or boom_keeper to the most threatened frontier port is a natural extension, if cheap.

### Step 3. Give the hire head context
Keep the one-hot and add these features to each offer:
- `owned_same/3`: free own copies of this kind;
- `stacks`: whether this kind stacks;
- `can_work_now`: an own port of the right kind exists, or it is global, or it's a combat or aboard kind and we attack;
- `my_shipyards/5`, `my_rigs/5`, `my_reactors/5`;
- `threat/50`: enemy crew inbound to my ports;
- `cap_slack/100`: crew cap minus total crew;
- `attack_ratio`: share of my recent launches that were attacks, or a simple recent count;
- `enemy_combat_specs`: combat specialists seen at visible enemy ports or ships, divided by 5;
- `my_specs/10`.

Also **improve the hint**, `Genome.ChooseHire` (or a new function for learners): skip kinds that can't work (an assayer without rigs, a shipwright without shipyards), skip non-stacking duplicates, and prefer combat specialists when under threat.

### Step 4. Bump the tactics revision
Set `TacticsSpec().Rev = 1`. Because inputs changed, the ten tactics networks restart from the hint once. Update the tests that assert head counts.

### Step 5. Measure it
- **Check games.** For each agent, record in the check's metrics map (`map[string]float64`, keys like `"spec_hires/agent-3"`):
  - hires per kind;
  - the share of hires that ever took effect, such as being in a fight or at a port of the right kind;
  - specialists launched per game, and the share of attacks that carried at least one specialist;
  - specialists lost to capture.
- **Learning page.** Add a "Specialists" panel: the top hired kinds per agent, how often they ride on attacks, and captures.

### Step 6. Tests
- **Hint tests:**
  - on a big attack the hint sends gunners and breachers;
  - it never sends the Commodore;
  - it keeps quartermaster, lamplighter and the like home;
  - it never sends the same specialist twice;
  - it moves an assayer to a rig.
- **Feature-length tests:** `len(options[i]) == FeatureCount(head)` for every recorded step. There is an existing test, `TestPolicyPlaysWithLearner`, that checks every head records decisions.
- **Determinism:** two games with the same seed give identical results.
- **Golden fingerprints:** unchanged for bot-only games.
- **A short self-play run:** specialists appear aboard ships (`ShipView.Specs` non-empty) and land at target ports.

### Files to change
- `policy/learner.go`: new head constants and names; feature names; `FeatureCount`/`FeatureNamesOf`; `learnHire` (new features); new `learnEscort` and `learnPlace`.
- `policy/policy.go`: pass `specIDs` at the launch sites (defence, heuristic attacks, `choose`); call escort and placement.
- `policy/genome.go`: a smarter `ChooseHire` hint (keep the old behaviour for non-learning bots, or gate it).
- `learner/net.go`: `TacticsSpec` gets `Rev: 1`.
- `arena/selfplay.go`: the new check metrics.
- `ui/src/routes/learning/+page.svelte`: the "Specialists" panel.
- Tests in `policy/`, `learner/` and `arena/`.

### Verification commands
```bash
go vet ./... && go test ./...
TIDE_TEST_DB=postgres://tide:tide@127.0.0.1:5432/postgres go test ./pgstore
cd ui && bun run check
```

---

## 6. What success looks like
After a long run (200k+ games, about 2 hours):
- Agents carry combat and attacking specialists on attacks, and hire them more when they attack more.
- Aboard and attacking specialists are hired only by agents that send them.
- Assayers, shipwrights and recruiters end up at ports of the right kind.
- Hire choices vary with the situation, and the agents differ from one another.
- Specialist captures don't explode, so the network learns the risk.
- `win_vs_run_start` stays above 50%, and agents beat the old blind-hiring versions.

## 7. Open questions for the owner
- Should the Commodore ever move, for example to flee a falling home port? This is risky; the suggestion is that it stays out of scope.
- Should `bots/` (the simple non-learning bots, not used in training) also carry specialists? Optional.
