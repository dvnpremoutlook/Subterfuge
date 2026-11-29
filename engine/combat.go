package engine

import (
	"math"
	"sort"
)

type side struct {
	owner    int
	crew     int
	specs    []*Specialist
	attacker bool
}

func (s *side) active(kind string) int { return countIn(s.specs, s.owner, kind) }

func (s *side) anyFree() bool {
	for _, x := range s.specs {
		if x.Owner == s.owner && x.Free() {
			return true
		}
	}
	return false
}

type combatOutcome struct {
	winner   int // 0 attacker, 1 defender, -1 nobody
	shield   float64
	escaped  []*Specialist // R-SPEC-WARDEN: loser specialists that flee instead
	captured []*Specialist
}

// combat resolves a fight. atPort means a ship attacking a port (defender is
// the port); hasShield means the port's shield is on. Mutates crew counts and
// specialist state. R-COMBAT-1..6
func (g *Game) combat(att, dfn *side, atPort, hasShield bool, shield float64) combatOutcome {
	sides := [2]*side{att, dfn}

	// 1. specialist phase. R-COMBAT-2
	type act struct {
		pr  int
		me  int
		sp  *Specialist
		ord int
	}
	var acts []act
	for i, sd := range sides {
		for _, s := range sd.specs {
			if s.Owner != sd.owner || !s.Free() {
				continue
			}
			switch s.Kind {
			case SpGunner, SpFireship, SpBosun:
			case SpAgitator:
				if !(atPort && i == 0) {
					continue
				}
			default:
				continue
			}
			acts = append(acts, act{defs[s.Kind].Priority, i, s, len(acts)})
		}
	}
	sort.SliceStable(acts, func(a, b int) bool { return acts[a].pr < acts[b].pr })
	for i := 0; i < len(acts); {
		j := i
		for j < len(acts) && acts[j].pr == acts[i].pr {
			j++
		}
		before := [2]int{att.crew, dfn.crew}
		var dCrew [2]int
		shieldMul := 1.0
		for _, a := range acts[i:j] {
			me, en := a.me, 1-a.me
			enemyMarine := sides[en].active(SpMarine) > 0 // R-SPEC-MARINE
			switch a.sp.Kind {
			case SpGunner: // R-SPEC-GUNNER
				if !enemyMarine {
					dCrew[en] -= int(param(SpGunner, "kill"))
				}
			case SpFireship: // R-SPEC-FIRESHIP
				if !enemyMarine {
					k := math.Floor(float64(before[en]) * param(SpFireship, "frac"))
					dCrew[en] -= int(math.Min(k, param(SpFireship, "max")))
				}
				a.sp.Dead = true
			case SpBosun: // R-SPEC-BOSUN
				k := math.Floor(float64(before[me]) * param(SpBosun, "frac"))
				dCrew[me] += int(math.Min(k, param(SpBosun, "max")))
			case SpAgitator: // R-SPEC-AGITATOR
				shieldMul *= param(SpAgitator, "shield_mult")
				if !enemyMarine {
					k := math.Floor(float64(before[en]) * param(SpAgitator, "frac"))
					dCrew[en] -= int(math.Min(k, param(SpAgitator, "max")))
				}
			}
		}
		for k := 0; k < 2; k++ {
			sides[k].crew = max(0, sides[k].crew+dCrew[k])
		}
		if hasShield && shieldMul != 1 {
			shield = math.Floor(shield * shieldMul)
		}
		i = j
	}

	// 2. shield phase. R-COMBAT-3, R-SPEC-BREACHER
	if atPort && hasShield {
		per := 1.0
		if att.active(SpBreacher) > 0 {
			per = param(SpBreacher, "per_crew")
		}
		points := math.Floor(shield) // only whole shield points absorb
		absorbed := min(att.crew, int(math.Ceil(points/per)))
		att.crew -= absorbed
		shield = math.Max(0, shield-float64(absorbed)*per)
	}

	// 3. crew phase. R-COMBAT-4, R-COMBAT-5
	out := combatOutcome{winner: -1, shield: shield}
	a, d := att.crew, dfn.crew
	var win, lose *side
	switch {
	case a > d:
		win, lose, out.winner = att, dfn, 0
	case d > a:
		win, lose, out.winner = dfn, att, 1
	default:
		af, df := att.anyFree(), dfn.anyFree()
		switch {
		case af && !df:
			win, lose, out.winner = att, dfn, 0
		case df && !af, atPort:
			win, lose, out.winner = dfn, att, 1 // at a port the defender holds a full tie
		}
	}
	if win == nil {
		att.crew, dfn.crew = 0, 0
		return out
	}
	lost := lose.crew
	win.crew = abs(a - d)
	lose.crew = 0
	if n := win.active(SpBoardingMstr); n > 0 { // R-SPEC-BOARDING_MASTER
		k := math.Floor(float64(lost) * param(SpBoardingMstr, "frac"))
		win.crew += n * int(math.Min(k, param(SpBoardingMstr, "max")))
	}

	// 4. capture phase. R-COMBAT-6, R-SPEC-WARDEN
	warden := atPort && lose == dfn && lose.active(SpWarden) > 0
	for _, s := range lose.specs {
		if s.Owner != lose.owner || !s.Free() {
			continue
		}
		if warden && s.Kind != SpCommodore {
			out.escaped = append(out.escaped, s)
			continue
		}
		s.CaptiveOf = win.owner
		out.captured = append(out.captured, s)
	}
	if len(out.captured) > 0 && (win.active(SpRansomer) > 0 || g.hasGlobal(win.owner, SpRansomer)) { // R-SPEC-RANSOMER
		g.Players[win.owner].Ore += float64(len(out.captured)) * param(SpRansomer, "ore")
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
