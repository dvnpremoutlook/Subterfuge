package policy

import (
	"math"
	"sort"

	"tidebound/engine"
)

// Specialist roles, as the learned tactics see them: where a specialist has
// to be for its effect (spec/rules.md, "Specialists").
const (
	RoleCombat    = "combat"    // in a fight: at a defended port or aboard an attacking ship
	RoleAttacking = "attacking" // aboard a ship attacking a port
	RoleAboard    = "aboard"    // aboard any ship
	RoleEconomy   = "economy"   // at a port of a particular kind
	RoleDefence   = "defence"   // at a port, for that port
	RoleGlobal    = "global"    // anywhere
)

// Roles lists the roles in feature order.
var Roles = []string{RoleCombat, RoleAttacking, RoleAboard, RoleEconomy, RoleDefence, RoleGlobal}

var specRole = map[string]string{
	engine.SpGunner: RoleCombat, engine.SpBosun: RoleCombat, engine.SpFireship: RoleCombat,
	engine.SpMarine: RoleCombat, engine.SpBoardingMstr: RoleCombat,
	engine.SpBreacher: RoleAttacking, engine.SpAgitator: RoleAttacking,
	engine.SpWindcaller: RoleAboard, engine.SpCourier: RoleAboard, engine.SpTidewright: RoleAboard,
	engine.SpSmokeRunner: RoleAboard,
	engine.SpShipwright:  RoleEconomy, engine.SpAssayer: RoleEconomy, engine.SpRecruiter: RoleEconomy,
	engine.SpWarden: RoleDefence, engine.SpMason: RoleDefence, engine.SpBoomKeeper: RoleDefence,
	engine.SpLookout:       RoleDefence,
	engine.SpQuartermaster: RoleGlobal, engine.SpCartographer: RoleGlobal, engine.SpProspector: RoleGlobal,
	engine.SpLamplighter: RoleGlobal, engine.SpSignalman: RoleGlobal, engine.SpRansomer: RoleGlobal,
}

// stacking kinds: several copies in one place each act (R-SPEC-0; combat
// specialists always stack in a fight).
var specStacks = map[string]bool{
	engine.SpGunner: true, engine.SpBosun: true, engine.SpFireship: true, engine.SpBoardingMstr: true,
	engine.SpAgitator: true, engine.SpShipwright: true, engine.SpQuartermaster: true,
	engine.SpAssayer: true, engine.SpRecruiter: true, engine.SpMason: true,
}

// RoleOf is a hireable specialist's role ("" for the Commodore).
func RoleOf(kind string) string { return specRole[kind] }

// Stacks reports whether copies of kind add up in one place.
func Stacks(kind string) bool { return specStacks[kind] }

// worksAt reports whether an economy specialist of kind works at a port of k.
func worksAt(kind string, k engine.Kind) bool {
	switch kind {
	case engine.SpShipwright:
		return k == engine.Shipyard
	case engine.SpAssayer:
		return k == engine.Rig
	case engine.SpRecruiter:
		return k == engine.Reactor || k == engine.Rig
	}
	return false
}

// launch kinds, as the escort head sees them
const (
	launchAttackPlayer  = iota // at another player's port
	launchAttackDormant        // at an unowned port
	launchReinforce            // crew to one of my ports (defence, stockpiling)
	launchRelocate             // moving a specialist to a port where it works
)

// tactical is what one check-in knows about specialists and threats; the
// escort and hire decisions read it.
type tactical struct {
	obs      *engine.Observation
	mine     map[int]engine.PortView
	threat   map[int]int  // enemy crew inbound, by my port
	reserved map[int]bool // specialists already leaving (pending or launched this check-in)
	home     int          // the Commodore's port (-1 if it is at sea)
}

func newTactical(obs *engine.Observation, mine map[int]engine.PortView) *tactical {
	t := &tactical{obs: obs, mine: mine, threat: map[int]int{}, reserved: map[int]bool{}, home: -1}
	for _, s := range obs.Ships {
		if s.Owner != obs.Me && !s.Gift {
			if _, ok := mine[s.TargetPort]; ok {
				t.threat[s.TargetPort] += s.Crew
			}
		}
	}
	for _, pl := range obs.Pending {
		for _, id := range pl.SpecIDs {
			t.reserved[id] = true
		}
	}
	for id, p := range mine {
		if hasSpec(p, engine.SpCommodore) {
			t.home = id
		}
	}
	return t
}

// movable lists my free specialists at port src that may leave, by ID (never
// the Commodore, a captive, another player's, or one already leaving).
func (t *tactical) movable(src int) []engine.SpecView {
	var out []engine.SpecView
	for _, s := range t.mine[src].Specs {
		if s.Owner == t.obs.Me && !s.Captive && s.Kind != engine.SpCommodore && !t.reserved[s.ID] {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// EscortFeatureNames documents the escort head's features. Each decision
// offers "go" and "stay" for one specialist; features prefixed go_/stay_
// are set only on that option, so the network can weigh the situation for
// each choice directly.
var EscortFeatureNames = func() []string {
	f := []string{"bias", "go", "stay", "heuristic"}
	for _, r := range Roles {
		f = append(f, "go_"+r)
	}
	f = append(f, "go_attack_player", "go_attack_dormant", "go_reinforce", "go_relocate",
		"go_margin/50", "go_crew/50", "go_travel_h/24", "go_dest_fit", "go_dest_threat/50",
		"go_src_threat/50", "go_src_home", "go_same_aboard/3", "go_aboard/5", "go_hour/max_h",
		"stay_src_fit", "stay_src_threat/50", "stay_src_home")
	for _, k := range engine.Hireable() {
		f = append(f, "go_k_"+k)
	}
	return f
}()

var escortIdx = func() map[string]int {
	m := map[string]int{}
	for i, n := range EscortFeatureNames {
		m[n] = i
	}
	return m
}()

// escortHint is the hand-written choice: does this specialist go along?
func escortHint(kind string, launch int, margin, crew int, destFit, srcFit bool, srcThreat int, same int) bool {
	if same > 0 && !Stacks(kind) {
		return false // one is enough
	}
	switch RoleOf(kind) {
	case RoleCombat:
		switch launch {
		case launchAttackPlayer:
			return margin >= 0 && crew >= 10 && srcThreat == 0
		case launchReinforce:
			return destFit && srcThreat == 0 // to a port under attack
		}
	case RoleAttacking:
		return launch == launchAttackPlayer && crew >= 10 && srcThreat == 0
	case RoleAboard:
		if kind == engine.SpCourier {
			return launch == launchReinforce && crew >= 10
		}
		return (launch == launchAttackPlayer || launch == launchAttackDormant) && crew >= 15
	case RoleEconomy:
		return (launch == launchRelocate || launch == launchReinforce || launch == launchAttackDormant) && destFit && !srcFit
	}
	return false
}

// worthAsking reports whether moving a specialist with this launch could
// have any effect (a game mechanic, not a strategy): global specialists work
// anywhere, and on a move between my own ports only a combat or defence
// specialist heading for a port under attack, an economy specialist heading
// for a port where it works, or an aboard specialist can gain anything.
func worthAsking(role string, launch int, destFit bool) bool {
	switch {
	case role == RoleGlobal:
		return false
	case launch == launchReinforce || launch == launchRelocate:
		return role == RoleAboard || destFit
	}
	return true
}

// escort asks the Learner, for each specialist free to leave src, whether it
// goes with a launch of crew to dest, and returns the chosen IDs (reserved).
func (b *Policy) escort(t *tactical, src, dest, crew, launch, margin int, only map[int]bool) []int {
	if b.Learner == nil {
		return nil
	}
	cands := t.movable(src)
	if len(cands) == 0 {
		return nil
	}
	obs := t.obs
	sp, dp := obs.Ports[src], obs.Ports[dest]
	var ids []int
	kinds := map[string]int{}
	for _, s := range cands {
		if only != nil && !only[s.ID] {
			continue
		}
		role := RoleOf(s.Kind)
		srcFit := role != RoleEconomy || worksAt(s.Kind, sp.Kind)
		destFit := false
		switch role {
		case RoleEconomy:
			destFit = worksAt(s.Kind, dp.Kind) && (dp.Owner == obs.Me || dp.Owner == engine.None)
		case RoleCombat, RoleDefence:
			destFit = launch == launchReinforce && t.threat[dest] > 0
		case RoleAttacking:
			destFit = launch == launchAttackPlayer
		case RoleAboard:
			destFit = launch != launchRelocate || s.Kind == engine.SpCourier
		}
		if !worthAsking(role, launch, destFit) {
			continue
		}
		if b.Stats.EscortOffered == nil {
			b.Stats.EscortOffered, b.Stats.EscortWent = map[string]int{}, map[string]int{}
		}
		b.Stats.EscortOffered[s.Kind]++
		heur := escortHint(s.Kind, launch, margin, crew, destFit, srcFit, t.threat[src], kinds[s.Kind])
		goOpt := make([]float64, len(EscortFeatureNames))
		stay := make([]float64, len(EscortFeatureNames))
		goOpt[0], stay[0] = 1, 1
		goOpt[1], stay[2] = 1, 1
		goOpt[3], stay[3] = b2f(heur), b2f(!heur)
		set := func(name string, v float64) { goOpt[escortIdx[name]] = v }
		set("go_"+role, 1)
		set([]string{"go_attack_player", "go_attack_dormant", "go_reinforce", "go_relocate"}[launch], 1)
		set("go_margin/50", math.Max(-2, math.Min(2, float64(margin)/50)))
		set("go_crew/50", float64(crew)/50)
		set("go_travel_h/24", obs.TravelH(src, dest)/24)
		set("go_dest_fit", b2f(destFit))
		set("go_dest_threat/50", float64(t.threat[dest])/50)
		set("go_src_threat/50", float64(t.threat[src])/50)
		set("go_src_home", b2f(src == t.home))
		set("go_same_aboard/3", float64(kinds[s.Kind])/3)
		set("go_aboard/5", float64(len(ids))/5)
		set("go_hour/max_h", obs.T/b.maxH())
		set("go_k_"+s.Kind, 1)
		stay[escortIdx["stay_src_fit"]] = b2f(srcFit)
		stay[escortIdx["stay_src_threat/50"]] = float64(t.threat[src]) / 50
		stay[escortIdx["stay_src_home"]] = b2f(src == t.home)
		went := b.pick(HeadEscort, [][]float64{goOpt, stay}) == 0
		if b.Trace != nil && b.Trace.Escort != nil {
			b.Trace.Escort(src, dest, s.ID, s.Kind, launch, went)
		}
		if went {
			b.Stats.EscortWent[s.Kind]++
			ids = append(ids, s.ID)
			kinds[s.Kind]++
			t.reserved[s.ID] = true
		}
	}
	return ids
}

// launch sends crew from src to dest with the specialists the escort head
// picks, and counts what went.
func (b *Policy) launch(o *engine.Orders, t *tactical, src, dest, crew, kind, margin int) int {
	return b.launchWith(o, t, src, dest, crew, kind, margin, nil)
}

// launchWith is launch with a planned package of specialists going for
// certain (an attack sized around them); the escort head decides the rest.
func (b *Policy) launchWith(o *engine.Orders, t *tactical, src, dest, crew, kind, margin int, pkg []int) int {
	ids := append([]int(nil), pkg...)
	if t != nil {
		for _, id := range pkg {
			t.reserved[id] = true
		}
		ids = append(ids, b.escort(t, src, dest, crew, kind, margin, nil)...)
	}
	id := o.Launch(src, dest, crew, ids, false)
	if id != 0 {
		b.Stats.SpecsLaunched += len(ids)
		if kind == launchAttackPlayer || kind == launchAttackDormant {
			b.Stats.Attacks++
			if len(ids) > 0 {
				b.Stats.AttacksWithSpecs++
			}
		}
	} else {
		for _, x := range ids {
			delete(t.reserved, x)
		}
	}
	return id
}

// fighters are the roles a specialist package for an attack is made of.
func fighter(kind string) bool { r := RoleOf(kind); return r == RoleCombat || r == RoleAttacking }

// packages adds attack candidates planned around the combat specialists at a
// port: for each player port among the targets, the source whose free
// combat and attacking specialists let the smallest crew take it (by the
// engine's own combat rules, against the defenders seen there), when that
// beats attacking with crew alone or makes a target reachable at all. The
// hint moves to a package when it saves at least 5 crew on the target the
// hand-written choice would attack first. At most 3 per pick. With
// useReserve it adds instead packages that commit some of the source's
// reserve, for targets with no option yet (never the hint).
func (b *Policy) packages(obs *engine.Observation, targets []target, committed map[int]bool, avail map[int]int,
	reserve int, cands *[]Candidate, heurOpen, useReserve bool) {
	t := b.tac
	type pk struct {
		src   int
		ids   []int
		kinds []string
	}
	var srcs []pk
	for id := range t.mine {
		var p pk
		for _, s := range t.movable(id) {
			if fighter(s.Kind) {
				p.ids, p.kinds = append(p.ids, s.ID), append(p.kinds, s.Kind)
			}
		}
		if len(p.ids) > 0 {
			p.src = id
			srcs = append(srcs, p)
		}
	}
	if len(srcs) == 0 {
		return
	}
	sort.Slice(srcs, func(i, j int) bool { return srcs[i].src < srcs[j].src })
	heurPort := -1
	for _, c := range *cands {
		if c.Features[11] > 0 {
			heurPort = c.Port
		}
	}
	offered := map[int]bool{}
	for _, c := range *cands {
		offered[c.Port] = true
	}
	added := 0
	for _, tg := range targets {
		if added >= 3 {
			break
		}
		p := obs.Ports[tg.id]
		if committed[tg.id] || p.Owner == engine.None || !tg.sized || useReserve && offered[tg.id] {
			continue
		}
		// the nearest source whose package saves crew; with useReserve,
		// only for targets with no option yet, from sources that must
		// commit some of their reserve (never crew held back for promised
		// gifts)
		bestNeed, best, bestRes := 0, -1, 0
		for i, s := range srcs {
			need := engine.CrewToTake(s.kinds, tg.defCrew, tg.defKinds, tg.shieldOn, tg.shield, maxCrewSearch) + int(b.G.Margin)
			res := 0
			if !useReserve && avail[s.src]-reserve < need {
				continue
			} else if useReserve {
				if avail[s.src]-reserve >= need || avail[s.src]-b.Intents.Hold < need {
					continue
				}
				res = need - (avail[s.src] - reserve)
			}
			if need >= tg.need {
				continue
			}
			if best < 0 || obs.TravelH(s.src, tg.id) < obs.TravelH(srcs[best].src, tg.id) {
				best, bestNeed, bestRes = i, need, res
			}
		}
		if best < 0 {
			continue
		}
		s := srcs[best]
		f := make([]float64, len(AttackFeatureNames))
		f[0] = 1
		f[1] = float64(bestNeed) / 50
		f[2] = obs.TravelH(s.src, tg.id) / 24
		f[4], f[5] = b2f(p.Kind == engine.Rig), b2f(p.Kind == engine.Reactor)
		f[8] = myOre(obs) / b.victory()
		f[10] = float64(avail[s.src]-reserve-bestNeed) / 50
		if r, ok := b.Intents.Relations[p.Owner]; ok {
			f[12], f[13], f[14], f[15], f[16] = b2f(r.Partner), r.Trust, r.Fear, r.Hostility, b2f(r.Betray)
		}
		f[17] = math.Min(3, float64(obs.Players[p.Owner].Ports)/float64(max(1, len(t.mine))))
		f[7] = obs.Players[p.Owner].Ore / b.victory()
		f[18] = obs.T / b.maxH()
		saved := tg.need - bestNeed
		f[fPkg], f[fPkgSpecs], f[fPkgSaved], f[fDefSpecs] = 1, float64(len(s.ids))/3, float64(saved)/50, float64(len(tg.defKinds))/3
		f[fReserve], f[fDefHidden] = float64(bestRes)/8, b2f(tg.hidden)
		if heurOpen && tg.id == heurPort && saved >= 5 && bestRes == 0 { // the hint takes the package instead
			for i := range *cands {
				(*cands)[i].Features[11] = 0
			}
			f[11] = 1
		}
		*cands = append(*cands, Candidate{Port: tg.id, Src: s.src, Need: bestNeed, Specs: s.ids, Features: f, Reserve: bestRes})
		added++
		if !useReserve {
			b.Stats.PackagesOffered++
		}
	}
}

// PlaceFeatureNames are the place head's features: for one specialist,
// "stay" and up to three of my ports to move it to. Features prefixed
// move_/stay_ are set only on that kind of option.
var PlaceFeatureNames = func() []string {
	f := []string{"bias", "stay", "move", "heuristic", "hour/max_h"}
	for _, r := range Roles {
		f = append(f, "move_"+r)
	}
	f = append(f, "move_fit", "move_travel_h/24", "move_dest_crew/50", "move_dest_threat/50",
		"move_dest_front/24", "move_dest_home", "move_dest_same/3",
		"stay_fit", "stay_src_crew/50", "stay_src_threat/50", "stay_src_front/24", "stay_src_home", "stay_src_same/3")
	for _, k := range engine.Hireable() {
		f = append(f, "move_k_"+k)
	}
	return f
}()

var placeIdx = func() map[string]int {
	m := map[string]int{}
	for i, n := range PlaceFeatureNames {
		m[n] = i
	}
	return m
}()

// placeEveryH is how often the place head reconsiders one specialist.
const placeEveryH = 12

// place lets the place head move specialists between my ports ahead of need:
// economy specialists to ports where they work, combat, attacking and aboard
// ones to the ports attacks leave from, defence ones to ports under threat.
// Each specialist is considered at most every placeEveryH hours; a move
// takes up to 5 crew as escort.
func (b *Policy) place(o *engine.Orders, t *tactical, ids []int, avail map[int]int, reserve int) {
	obs := t.obs
	if b.placed == nil {
		b.placed = map[int]float64{}
	}
	// front: days from each of my ports to the nearest visible enemy port (4 = far)
	front := map[int]float64{}
	for _, id := range ids {
		front[id] = 4
		for _, p := range obs.Ports {
			if p.Owner != engine.None && p.Owner != obs.Me && p.Visible {
				front[id] = math.Min(front[id], obs.TravelH(id, p.ID)/24)
			}
		}
	}
	count := func(port int, match func(string) bool) int {
		n := 0
		for _, s := range t.mine[port].Specs {
			if s.Owner == obs.Me && !s.Captive && match(s.Kind) {
				n++
			}
		}
		return n
	}
	// attack sources: my ports with the most crew to spare near the front
	sources := append([]int(nil), ids...)
	score := func(id int) float64 { return float64(avail[id]-reserve)/50 - front[id] }
	sort.SliceStable(sources, func(i, j int) bool { return score(sources[i]) > score(sources[j]) })
	wide := sources[:min(5, len(sources))] // a port still good enough to stay at
	sources = sources[:min(3, len(sources))]
	for _, src := range ids {
		for _, s := range t.movable(src) {
			role := RoleOf(s.Kind)
			if role == RoleGlobal {
				continue
			}
			if last, ok := b.placed[s.ID]; ok && obs.T-last < placeEveryH {
				continue
			}
			fitIn := func(port int, list []int) bool {
				switch role {
				case RoleEconomy:
					return worksAt(s.Kind, t.mine[port].Kind)
				case RoleDefence:
					return t.threat[port] > 0
				}
				for _, x := range list { // combat, attacking, aboard: where attacks leave from
					if x == port {
						return true
					}
				}
				return false
			}
			fitAt := func(port int) bool { return fitIn(port, sources) }
			var dests []int // up to 3 ports where it would be useful, nearest first
			for _, id := range ids {
				if id != src && fitAt(id) && (role == RoleDefence || t.threat[id] == 0) {
					dests = append(dests, id)
				}
			}
			if len(dests) == 0 {
				continue
			}
			sort.SliceStable(dests, func(i, j int) bool { return obs.Dist(src, dests[i]) < obs.Dist(src, dests[j]) })
			dests = dests[:min(3, len(dests))]
			b.placed[s.ID] = obs.T
			srcFit := fitIn(src, wide) // hysteresis: don't chase small changes
			sameKind := func(k string) bool { return k == s.Kind }
			// hint: economy and defence specialists go where they work; fighters
			// leave the home port only beyond two of their role there
			move := false
			switch role {
			case RoleEconomy:
				move = !srcFit
			case RoleDefence:
				move = !srcFit && t.threat[src] == 0
			default:
				move = !srcFit && (src != t.home || count(src, func(k string) bool { return RoleOf(k) == role }) > 2)
			}
			stay := make([]float64, len(PlaceFeatureNames))
			stay[0], stay[1], stay[3], stay[4] = 1, 1, b2f(!move), obs.T/b.maxH()
			stay[placeIdx["stay_fit"]] = b2f(srcFit)
			stay[placeIdx["stay_src_crew/50"]] = float64(avail[src]) / 50
			stay[placeIdx["stay_src_threat/50"]] = float64(t.threat[src]) / 50
			stay[placeIdx["stay_src_front/24"]] = front[src]
			stay[placeIdx["stay_src_home"]] = b2f(src == t.home)
			stay[placeIdx["stay_src_same/3"]] = float64(count(src, sameKind)) / 3
			opts := [][]float64{stay}
			for i, d := range dests {
				f := make([]float64, len(PlaceFeatureNames))
				f[0], f[2], f[3], f[4] = 1, 1, b2f(move && i == 0), obs.T/b.maxH()
				f[placeIdx["move_"+role]] = 1
				f[placeIdx["move_fit"]] = 1
				f[placeIdx["move_travel_h/24"]] = obs.TravelH(src, d) / 24
				f[placeIdx["move_dest_crew/50"]] = float64(avail[d]) / 50
				f[placeIdx["move_dest_threat/50"]] = float64(t.threat[d]) / 50
				f[placeIdx["move_dest_front/24"]] = front[d]
				f[placeIdx["move_dest_home"]] = b2f(d == t.home)
				f[placeIdx["move_dest_same/3"]] = float64(count(d, sameKind)) / 3
				f[placeIdx["move_k_"+s.Kind]] = 1
				opts = append(opts, f)
			}
			i := b.pick(HeadPlace, opts)
			if i <= 0 || i > len(dests) {
				continue
			}
			crew := max(0, min(5, avail[src]-reserve))
			if o.Launch(src, dests[i-1], crew, []int{s.ID}, false) != 0 {
				avail[src] -= crew
				t.reserved[s.ID] = true
				b.Stats.SpecsLaunched++
				b.Stats.Placements++
				if role == RoleEconomy {
					b.Stats.Relocations++
				}
			}
		}
	}
}

// Trace receives a learned policy's choices as it makes them (evaluation).
type Trace struct {
	// Attack gets each attack decision's candidates (the last is "no
	// attack") and the index chosen.
	Attack func(cands []Candidate, chosen, pick int) // pick: which attack decision of the check-in (0 = first)
	// Escort gets each go-or-stay decision: the launch's source and
	// destination, the specialist, the launch kind (0 attack on a player
	// port, 1 on a dormant port, 2 reinforcement, 3 relocation) and whether
	// it went.
	Escort func(src, dest, specID int, kind string, launch int, went bool)
}
