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
		if b.Learner.Pick(HeadEscort, [][]float64{goOpt, stay}) == 0 {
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
	var ids []int
	if t != nil {
		ids = b.escort(t, src, dest, crew, kind, margin, nil)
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

// relocate offers each economy specialist idle at a port where it doesn't
// work a move to the nearest safe port of mine where it does (with a small
// escort when crew can be spared). The escort head decides.
func (b *Policy) relocate(o *engine.Orders, t *tactical, ids []int, avail map[int]int, reserve int) {
	obs := t.obs
	for _, src := range ids {
		for _, s := range t.movable(src) {
			if RoleOf(s.Kind) != RoleEconomy || worksAt(s.Kind, t.mine[src].Kind) {
				continue
			}
			dest, best := -1, math.Inf(1)
			for _, id := range ids {
				p := t.mine[id]
				if id == src || !worksAt(s.Kind, p.Kind) || t.threat[id] > 0 {
					continue
				}
				if d := obs.Dist(src, id); d < best {
					dest, best = id, d
				}
			}
			if dest < 0 {
				continue
			}
			crew := max(0, min(5, avail[src]-reserve))
			go1 := b.escort(t, src, dest, crew, launchRelocate, 0, map[int]bool{s.ID: true})
			if len(go1) == 0 {
				continue
			}
			if o.Launch(src, dest, crew, go1, false) != 0 {
				avail[src] -= crew
				b.Stats.SpecsLaunched += len(go1)
				b.Stats.Relocations += len(go1)
			} else {
				delete(t.reserved, s.ID)
			}
		}
	}
}
