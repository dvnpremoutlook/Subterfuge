package engine

// FightForecast is the predicted outcome of a ship attacking a port.
type FightForecast struct {
	AttackerWins bool
	AttackerLeft int     // attacking crew left if it wins
	DefenderLeft int     // defending crew left if the port holds
	Shield       float64 // shield left
}

// PredictPortFight runs the engine's own combat (R-COMBAT-1..6 and every
// specialist rule) on a throwaway copy: attCrew crew with specialists of
// attKinds attacking a port with defCrew crew, defKinds specialists and the
// given shield. It is exact for the fight as described; what the attacker
// sees of the port (fog, crew produced before arrival) is the caller's
// estimate. Nothing in any game changes.
func PredictPortFight(attCrew int, attKinds []string, defCrew int, defKinds []string, shieldOn bool, shield float64) FightForecast {
	g := &Game{Players: []*Player{{ID: 0, Alive: true}, {ID: 1, Alive: true}}}
	mk := func(owner int, kinds []string) []*Specialist {
		out := make([]*Specialist, 0, len(kinds))
		for i, k := range kinds {
			out = append(out, &Specialist{ID: owner*1000 + i, Kind: k, Owner: owner, CaptiveOf: None})
		}
		return out
	}
	att := &side{owner: 0, crew: attCrew, specs: mk(0, attKinds), attacker: true}
	dfn := &side{owner: 1, crew: defCrew, specs: mk(1, defKinds)}
	out := g.combat(att, dfn, true, shieldOn, shield)
	return FightForecast{AttackerWins: out.winner == 0, AttackerLeft: att.crew, DefenderLeft: dfn.crew, Shield: out.shield}
}

// CrewToTake is the least crew that, with attKinds aboard, takes the port in
// PredictPortFight (searching up to limit; limit+1 if even that fails).
// Winning is monotone in attacking crew under the combat rules.
func CrewToTake(attKinds []string, defCrew int, defKinds []string, shieldOn bool, shield float64, limit int) int {
	lo, hi := 0, limit+1 // invariant: lo loses (or is 0), hi wins (or is past the limit)
	if !PredictPortFight(limit, attKinds, defCrew, defKinds, shieldOn, shield).AttackerWins {
		return limit + 1
	}
	hi = limit
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if PredictPortFight(mid, attKinds, defCrew, defKinds, shieldOn, shield).AttackerWins {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}
