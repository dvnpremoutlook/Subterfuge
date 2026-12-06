package policy

import (
	"math"

	"tidebound/engine"
)

// CriticExtraNames are situation features that only the residual state critic
// reads (learner.Residual; the critic experiment, docs/CRITIC.md). They're
// recorded after StateNames with every decision. The existing value heads read
// only the first len(StateNames) entries, so recording these changes nothing
// they compute. Like StateNames, they come from the player's own observation
// alone. Ships and threats are the visible ones; hidden ones are unknown and
// not counted. No decision's choice, future or outcome enters them.
var CriticExtraNames = []string{
	"e_inflight_crew/50",  // my crew at sea
	"e_ships/10",          // my ships at sea
	"e_threat_max/50",     // the largest visible hostile crew heading to one of my ports
	"e_threatened_share",  // share of my ports with visible hostile ships heading to them
	"e_exposed_share",     // share of my ports whose visible incoming hostile crew exceeds their garrison
	"e_garrison/400",      // crew in my ports
	"e_specs_transit/10",  // my specialists aboard my ships
	"e_specs_captive/10",  // my specialists held captive (where I can see them)
	"e_captives_held/10",  // others' specialists captive in my ports
	"e_proj_ore/victory",  // my ore at the time limit at my current rate, /victory, clipped to [0, 3], /3
	"e_proj_lead/victory", // the best other player's, the same way (public ore and rates)
	"e_pending/10",        // my launches committed but not yet sailed
	"e_pact_room/2",       // pacts I may still join (no limit = 1)
}

// CriticContextNames describe the decision itself, recorded per pick: how
// many decisions this check-in made before it (the first pick is 0). It is
// known before the choice and is the same whichever option is chosen.
var CriticContextNames = []string{"c_pick/8"}

// CriticNames is everything a decision records for the critics, in order:
// StateNames, CriticExtraNames, CriticContextNames.
var CriticNames = append(append(append([]string(nil), StateNames...), CriticExtraNames...), CriticContextNames...)

// CriticStateOf is StateOf followed by CriticExtraNames, with room for the
// context features (zero here; WithPick sets them). payoutH is the hours
// per ore payout (engine.Config.RigPayoutH; 0 = no projection).
func CriticStateOf(obs *engine.Observation, maxH, victory, payoutH float64) []float64 {
	x := make([]float64, len(CriticNames))
	copy(x, StateOf(obs, maxH, victory))
	if obs == nil {
		return x
	}
	e := x[len(StateNames):]
	mine := map[int]bool{}
	nMine := 0
	garrison := 0
	for _, p := range obs.Ports {
		if p.Owner != obs.Me {
			continue
		}
		mine[p.ID] = true
		nMine++
		garrison += p.Crew
		for _, s := range p.Specs {
			if s.Captive && s.Owner != obs.Me {
				e[8]++
			}
		}
	}
	for _, p := range obs.Ports {
		if p.Owner == obs.Me {
			continue
		}
		for _, s := range p.Specs {
			if s.Captive && s.Owner == obs.Me {
				e[7]++
			}
		}
	}
	incoming := map[int]int{}
	for _, s := range obs.Ships {
		if s.Owner == obs.Me {
			e[0] += float64(s.Crew)
			e[1]++
			for _, sp := range s.Specs {
				if sp.Owner == obs.Me && !sp.Captive {
					e[6]++
				}
			}
			continue
		}
		if !s.Gift && s.TargetPort >= 0 && mine[s.TargetPort] {
			incoming[s.TargetPort] += s.Crew
		}
	}
	crewAt := map[int]int{}
	for _, p := range obs.Ports {
		crewAt[p.ID] = p.Crew
	}
	maxThreat, exposed := 0, 0
	for port, c := range incoming {
		maxThreat = max(maxThreat, c)
		if c > crewAt[port] {
			exposed++
		}
	}
	e[0] /= 50
	e[1] /= 10
	e[2] = float64(maxThreat) / 50
	if nMine > 0 {
		e[3] = float64(len(incoming)) / float64(nMine)
		e[4] = float64(exposed) / float64(nMine)
	}
	e[5] = float64(garrison) / 400
	e[6] /= 10
	e[7] /= 10
	e[8] /= 10
	if payoutH > 0 && victory > 0 {
		left := math.Max(0, maxH-obs.T) / payoutH
		proj := func(p engine.PlayerView) float64 {
			return math.Max(0, math.Min(3, (p.Ore+float64(p.OreRate)*left)/victory)) / 3
		}
		for _, p := range obs.Players {
			switch {
			case p.ID == obs.Me:
				e[9] = proj(p)
			case p.Alive:
				e[10] = math.Max(e[10], proj(p))
			}
		}
	}
	e[11] = float64(len(obs.Pending)) / 10
	if obs.PactRoom < 0 {
		e[12] = 1
	} else {
		e[12] = math.Min(2, float64(obs.PactRoom)) / 2
	}
	return x
}

// WithPick is a copy of a CriticStateOf result for the k-th decision (from
// 0) of its check-in.
func WithPick(state []float64, k int) []float64 {
	x := append([]float64(nil), state...)
	if len(x) == len(CriticNames) {
		x[len(x)-1] = math.Min(float64(k), 8) / 8
	}
	return x
}
