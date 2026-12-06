package policy

import (
	"math"

	"tidebound/engine"
)

// StateNames describe a player's situation as the value heads (critics) of
// both models see it, besides the options of a decision. Only the value
// estimates read it; what the networks choose and the reward don't change.
var StateNames = []string{"s_ore/victory", "s_hour/max_h", "s_ports/20", "s_port_share", "s_crew/cap",
	"s_cap/400", "s_threat/50", "s_rigs/5", "s_shipyards/5", "s_reactors/5", "s_specs/10", "s_alive/10",
	"s_ore_rank", "s_leader_ore/victory", "s_pacts/2", "s_ore_rate/10"}

// StateOf is a player's situation from its observation (only what it can
// see), in StateNames order.
func StateOf(obs *engine.Observation, maxH, victory float64) []float64 {
	x := make([]float64, len(StateNames))
	if obs == nil {
		return x
	}
	var me engine.PlayerView
	alive, ahead, owned, leader := 0, 0, 0, 0.0
	for _, p := range obs.Players {
		if p.ID == obs.Me {
			me = p
		}
	}
	for _, p := range obs.Players {
		if !p.Alive {
			continue
		}
		alive++
		owned += p.Ports
		if p.ID != obs.Me {
			if p.Ore > me.Ore {
				ahead++
			}
			leader = math.Max(leader, p.Ore)
		}
	}
	threat, specs := 0, 0
	var rigs, yards, reactors int
	for _, p := range obs.Ports {
		if p.Owner != obs.Me {
			continue
		}
		switch p.Kind {
		case engine.Rig:
			rigs++
		case engine.Shipyard:
			yards++
		case engine.Reactor:
			reactors++
		}
		for _, s := range p.Specs {
			if s.Owner == obs.Me && !s.Captive {
				specs++
			}
		}
	}
	for _, s := range obs.Ships {
		if s.Owner != obs.Me && !s.Gift && s.TargetPort >= 0 && s.TargetPort < len(obs.Ports) && obs.Ports[s.TargetPort].Owner == obs.Me {
			threat += s.Crew
		}
	}
	x[0] = me.Ore / victory
	x[1] = obs.T / maxH
	x[2] = float64(me.Ports) / 20
	if owned > 0 {
		x[3] = float64(me.Ports) / float64(owned)
	}
	if obs.Cap > 0 {
		x[4] = float64(obs.TotalCrew) / float64(obs.Cap)
	}
	x[5] = float64(obs.Cap) / 400
	x[6] = float64(threat) / 50
	x[7], x[8], x[9] = float64(rigs)/5, float64(yards)/5, float64(reactors)/5
	x[10] = float64(specs) / 10
	x[11] = float64(alive) / 10
	if alive > 1 {
		x[12] = float64(ahead) / float64(alive-1)
	}
	x[13] = leader / victory
	n := 0
	for _, k := range obs.Pacts {
		if k.Status == engine.PactActive && (k.A == obs.Me || k.B == obs.Me) {
			n++
		}
	}
	x[14] = float64(n) / 2
	x[15] = float64(me.OreRate) / 10
	return x
}

// StateLearner is a Learner that also records the player's situation with
// each decision, for its value estimates (a *learner.Sampler).
type StateLearner interface {
	PickState(h Head, options [][]float64, state []float64) int
}

// pick asks the Learner for head h, with the situation when it records it.
func (b *Policy) pick(h Head, opts [][]float64) int {
	if sl, ok := b.Learner.(StateLearner); ok {
		if b.stateObs != b.lastObs || b.state == nil { // once per observation
			b.state, b.stateObs, b.picks = CriticStateOf(b.lastObs, b.maxH(), b.victory(), b.payoutH()), b.lastObs, 0
		}
		st := WithPick(b.state, b.picks)
		b.picks++
		return sl.PickState(h, opts, st)
	}
	return b.Learner.Pick(h, opts)
}
