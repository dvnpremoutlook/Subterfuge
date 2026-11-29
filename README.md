# Tidebound

Tidebound is a slow, real-time naval strategy game. Players hold ports,
build up crew, launch ships across a wrapping sea and race to 200 ore. This
repository contains a deterministic Go engine, bots, a batch simulator and a
browser UI for playing against bots and watching replays.

The game is specified in [`spec/`](spec/) and built spec-first: rules are
numbered, every rule has an executable scenario, and the tests fail if a rule
is left untested. See [`spec/README.md`](spec/README.md) for the workflow.

Requirements: Go 1.24 or newer. There are no other dependencies.

## Quick start

```bash
go test ./...
```

```bash
go run ./cmd/tideserver
```

Then open http://127.0.0.1:8080. Press ▶ to start the clock.

```bash
go run ./cmd/tidesim -games 100 -bots greedy,greedy,greedy-aggro,greedy-miner,random,passive -out results.csv
```

```bash
go run ./cmd/tidesim -games 1 -seed 7 -replay replay.json
```

```bash
go run ./cmd/tidesim -games 50 -set ship_speed=1.5 -set sonar_radius=30
```

A 6-player bot game takes about 0.07 s. `-workers N` sets how many games run
in parallel; the default is all cores. A `replay.json` file can be opened in
the UI's **Replay** tab with **Load file…**.

## Layout

| Path | What |
|---|---|
| `spec/rules.md` | The rules, numbered (R-COMBAT-3, R-SPEC-GUNNER, …) |
| `spec/specialists.json` | The 25-specialist roster and all of its numbers |
| `spec/scenarios/` | 47 executable scenarios, one or more per rule |
| `engine/` | The game engine; comments cite rule IDs |
| `conformance/` | Runs the scenarios and checks rule coverage |
| `bots/` | Passive, random and greedy bots (with aggro and miner variants) |
| `cmd/tidesim` | Batch runner: CSV results, JSON replays |
| `cmd/tideserver` | HTTP server plus the embedded web UI (`web/static`) |

## The game in brief

- **Ports.** Shipyards make 6 crew every 8 h. Reactors raise your crew cap
  by 50 and have strong shields. Rigs pay ore every day.
- **Ships** carry crew and specialists. A ship leaves 10 minutes after you
  order it, and you can cancel it until then.
- **Combat** runs in four phases: specialists, shield, crew, capture.
- **Ore.** Each rig pays one ore per port you own every 24 h. 200 ore wins.
- **Commodore.** Your leader hires a specialist every 18 h. Lose it and you
  are out.
- **Fog of war.** You see only within sonar range of your ports.

### Specialists

| Role | Specialists |
|---|---|
| Leader | Commodore |
| Combat | Gunner, Boarding Master, Bosun, Breacher, Fireship, Marine, Warden |
| Movement | Windcaller, Cartographer, Courier, Tidewright |
| Economy | Shipwright, Quartermaster, Prospector, Assayer, Recruiter, Ransomer |
| Defense | Mason, Lamplighter, Boom Keeper |
| Intelligence | Lookout, Signalman, Smoke Runner |
| Subversion | Agitator |

Exact effects are in `spec/rules.md` (section *Specialists*) and in the UI.

## Playing in the browser

- **Select a port.** Click one of your ports to select it.
- **Send a ship.** Set the crew, tick any specialists to send, then press
  **Send…** and click a target port. Clicking an enemy ship sends an
  interceptor instead. Esc cancels.
- **Gift.** Tick *Send as a gift* to give crew to another player.
- **Other actions.** **Build rig** and **Shield off/on** act on the selected
  port. **Back** (in the players list) backs a player you lead by 20 or more
  ore.
- **Hiring.** Hire offers appear on the right when your Commodore can hire.
- **Clock.** Space pauses. The speed menu sets game hours per real second,
  and **+1 h** jumps ahead.

## Writing a bot

```go
type MyBot struct{ bots.Base }

func (b *MyBot) Act(obs *engine.Observation, o *engine.Orders) {
	for _, p := range obs.Mine() {
		// p.Crew, p.Shield, p.Specs; obs.Ports, obs.Ships (fogged), obs.Players
		// obs.Dist(a, b), obs.TravelH(a, b), obs.RigCost, obs.Cap
		// o.Launch(src, target, crew, specIDs, gift); o.Intercept(src, shipID, crew, specIDs)
		// o.BuildRig(id); o.Shield(id, on); o.Back(player); o.Cancel(orderID)
	}
}
```

Register it in `bots.Factories` to use it from `tidesim` and the UI.
`Base.HirePrefs` sets which specialists the bot prefers to hire.

## Calibration

The values under "calibration guesses" in `engine/config.go` (ship speed,
sonar, map density, rig costs) are tunable with `-set`. With the defaults,
bot games last about 14 days of game time.
