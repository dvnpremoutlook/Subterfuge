package arena

import (
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
)

// GameRecord is everything needed to rebuild a finished game exactly at any
// moment (engine.NewReplay): seed, config, seat names and every order.
type GameRecord struct {
	Seed   int64             `json:"seed"`
	Config *engine.Config    `json:"config"`
	Names  []string          `json:"names"`
	Orders []engine.OrderRec `json:"orders"`
	Hours  float64           `json:"hours"`  // when it ended
	Final  string            `json:"final"`  // engine.StateHash at the end, to check a rebuild
	Winner int               `json:"winner"` // -1 none
}

// RecordOf records a game played with RecordOrders on.
func RecordOf(g *engine.Game) GameRecord {
	r := GameRecord{Seed: g.Seed, Config: g.Cfg, Orders: g.OrderLog, Hours: g.T, Final: g.StateHash(), Winner: -1}
	for _, p := range g.Players {
		r.Names = append(r.Names, p.Name)
	}
	if g.Result != nil {
		r.Winner = g.Result.Winner
	}
	return r
}

// Rebuild replays the record up to (not including) the step at hour t: the
// position as it stood just before any seat checked in at t.
func (r GameRecord) Rebuild(t float64) *engine.Game {
	c := *r.Config
	g := engine.NewReplay(r.Seed, &c, r.Names, r.Orders)
	for g.Result == nil && g.T < t-1e-9 {
		g.Step()
	}
	return g
}

// AgentSeat builds agent name as training seats are built, playing lineup
// l's networks (greedy: always the most likely choice), with reputations
// from mem (nil = none).
func AgentSeat(name string, l Lineup, mem diplomat.ProfileSource, seed int64, greedy bool) *diplomat.Agent {
	persona := AgentPersona(mem, name)
	a := diplomat.NewAgent(name, persona, diplomat.NewNetBrain(persona, nil), policy.New(policy.DefaultGenome()), nil, mem)
	a.SelfMade = true
	n := l.n[name]
	AttachNets(a, n.tac, n.dip, seed, false)
	if greedy {
		setGreedy(a)
	}
	return a
}

// TacticsOf is an agent's tactics policy (nil if it has none).
func TacticsOf(a *diplomat.Agent) *policy.Policy {
	p, _ := a.Tactics.(*policy.Policy)
	return p
}

// LineupNets is lineup l's networks for agent name.
func (l Lineup) LineupNets(name string) (tac, dip *learner.Net) {
	n := l.n[name]
	return n.tac, n.dip
}
