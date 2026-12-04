package arena

// Strategic continuations (the continuation-value pilot, read-only): a
// source game is ordinary self-play (every seat an agent with its own
// networks, sampling at temperature 1, no reputations), deterministic given
// its seed. A branch replays the source game from the start with the same
// seeds, so every agent's memory, relations, pending orders and random
// streams are exactly as they were, forces one attack decision of one
// actor once, and plays on to the normal end with every seat active. With
// a replicate seed, every seat's samplers and the engine's random stream are
// reseeded right after the step that held the forced decision, so
// replicates differ; without one, the continuation is the source game's own
// (a forced no-op must then reproduce it exactly).

import (
	"math/rand"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
)

// CVBranch is one continuation to play.
type CVBranch struct {
	Seed   int64  // source game seed
	Actor  int    // seat whose decision is forced
	At     int    // its attack decision to force (counted from 0)
	Option int    // option to take there
	Hash   string // the options there must fingerprint to this
	// RepSeed reseeds every stream after the forced decision; NoReseed
	// keeps the source game's own streams.
	RepSeed  int64
	NoReseed bool
}

// CVOutcome is how a game ended, for the actor (or every seat).
type CVOutcome struct {
	Fired     bool    `json:"fired"`
	Mismatch  string  `json:"mismatch,omitempty"`
	Baseline  int     `json:"baseline"`
	Launched  int     `json:"launched"` // 1 forced attack launched, 0 refused, -1 hold or not fired
	ForcedH   float64 `json:"forced_h"`
	Reward    float64 `json:"reward"` // finishing-place reward (production table)
	Win       bool    `json:"win"`
	Alive     bool    `json:"alive"`
	Ore       float64 `json:"ore"`
	Ports     int     `json:"ports"`
	Betrayals int     `json:"betrayals"` // pacts the actor broke
	Dead      int     `json:"eliminated"`
	Hours     float64 `json:"hours"`
	Attacks   int     `json:"attacks"`
	Reserve   int     `json:"reserve_attacks"`
	Package   int     `json:"package_attacks"`
	Specs     int     `json:"specs_launched"`
	EndHash   string  `json:"end_hash"`
	Agents    int     `json:"agents"` // seats played by agents with networks (all of them)
}

// CVSeats are the source game's seats.
func CVSeats(l Lineup, seed int64) []engine.Bot {
	names := AgentNames()
	bots := make([]engine.Bot, len(names))
	for p, nm := range names {
		bots[p] = AgentSeat(nm, l, nil, seed*31+int64(p), false)
	}
	return bots
}

// watchForce gives a seat's policy a force, fed the attack head's
// probabilities by its sampler's probe hook.
func watchForce(a *diplomat.Agent, f *policy.AttackForce) {
	p := TacticsOf(a)
	if p == nil {
		return
	}
	if s, ok := p.Learner.(*learner.Sampler); ok {
		prev := s.Probe
		s.Probe = func(h int, opts [][]float64, pr []float64, chosen int) {
			if h == int(policy.HeadAttack) {
				f.P = pr
			}
			if prev != nil {
				prev(h, opts, pr, chosen)
			}
		}
	}
	p.Force = f
}

// PlaySource plays a source game, telling observe every attack decision of
// every seat; it returns every seat's outcome.
func PlaySource(l Lineup, cfg *engine.Config, seed int64, observe func(seat int, d policy.ForceDecision)) []CVOutcome {
	bots := CVSeats(l, seed)
	for s, b := range bots {
		s := s
		f := &policy.AttackForce{At: -1}
		if observe != nil {
			f.Observe = func(d policy.ForceDecision) { observe(s, d) }
		}
		watchForce(b.(*diplomat.Agent), f)
	}
	g := engine.New(bots, seed, cfg, AgentNames())
	g.Run()
	out := make([]CVOutcome, len(bots))
	for s := range bots {
		out[s] = outcomeOf(g, bots, s)
	}
	return out
}

// PlayBranch plays one continuation.
func PlayBranch(l Lineup, cfg *engine.Config, br CVBranch) CVOutcome {
	bots := CVSeats(l, br.Seed)
	f := &policy.AttackForce{At: br.At, Option: br.Option, Hash: br.Hash, Launched: -1}
	watchForce(bots[br.Actor].(*diplomat.Agent), f)
	g := engine.New(bots, br.Seed, cfg, AgentNames())
	switched := br.NoReseed
	for g.Result == nil {
		g.Step()
		if f.Fired && !switched {
			switched = true
			reseedAll(g, bots, br.RepSeed)
		}
	}
	o := outcomeOf(g, bots, br.Actor)
	o.Fired, o.Mismatch, o.Launched, o.ForcedH = f.Fired, f.Mismatch, f.Launched, f.FiredH
	o.Baseline = -1
	if f.Fired {
		o.Baseline = f.Baseline
	} else if o.Mismatch == "" {
		o.Mismatch = "the decision was never reached"
	}
	return o
}

// reseedAll gives every seat's samplers and the engine new random streams.
func reseedAll(g *engine.Game, bots []engine.Bot, seed int64) {
	for s, b := range bots {
		a, ok := b.(*diplomat.Agent)
		if !ok {
			continue
		}
		if p := TacticsOf(a); p != nil {
			if sm, ok := p.Learner.(*learner.Sampler); ok {
				sm.Rng = rand.New(rand.NewSource(seed*7919 + int64(s)))
			}
		}
		if nb := netBrain(a); nb != nil {
			if sm, ok := nb.Net.(*learner.Sampler); ok {
				sm.Rng = rand.New(rand.NewSource((seed*7919 + int64(s)) ^ 0x5eed))
			}
		}
	}
	g.Reseed(seed ^ 0x7e5eed)
}

func outcomeOf(g *engine.Game, bots []engine.Bot, s int) CVOutcome {
	r := g.Result
	o := CVOutcome{Reward: PlacementRewards(g)[s], Win: r.Winner == s, Alive: r.Alive[s], Ore: r.Ore[s], Hours: r.Hours,
		EndHash: g.StateHash(), Launched: -1}
	for _, pt := range g.Ports {
		if pt.Owner == s {
			o.Ports++
		}
	}
	for _, pk := range g.Pacts {
		if pk.Status == engine.PactBroken && pk.BrokenBy == s {
			o.Betrayals++
		}
	}
	for p := range r.Alive {
		if !r.Alive[p] {
			o.Dead++
		}
	}
	for _, b := range bots {
		if a, ok := b.(*diplomat.Agent); ok && TacticsOf(a) != nil && TacticsOf(a).Learner != nil {
			o.Agents++
		}
	}
	if a, ok := bots[s].(*diplomat.Agent); ok {
		if p := TacticsOf(a); p != nil {
			o.Attacks, o.Reserve, o.Package, o.Specs = p.Stats.Attacks, p.Stats.ReserveAttacks, p.Stats.PackageAttacks, p.Stats.SpecsLaunched
		}
	}
	return o
}
