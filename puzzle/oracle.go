// Package puzzle builds, certifies and evaluates tactical specialist puzzles
// (cmd/tidepuzzle): positions from real games (natural), real positions with
// checked edits (enhanced) and constructed stress tests (extreme). Answers
// come from the engine's own rules: single fights from engine.PredictPortFight
// (the real combat code on a copy), plans from engine continuations. Nothing
// here changes the game, the agents or training.
package puzzle

import (
	"fmt"
	"sort"
	"strings"

	"tidebound/engine"
	"tidebound/policy"
)

// Fight is one launch at one port, as the oracle searches it: eligible
// friendly specialists at the source (combat and attacking roles: the only
// ones with an effect in a port fight), crew that may be sent, and the
// defenders as known in the oracle's information mode.
type Fight struct {
	Source   int      `json:"source"`
	Target   int      `json:"target"`
	Avail    int      `json:"avail"`     // crew the source can send now (its crew less pending launches)
	SpecIDs  []int    `json:"spec_ids"`  // eligible specialists at the source (ID order)
	Kinds    []string `json:"kinds"`     // their kinds, same order
	DefCrew  int      `json:"def_crew"`  // defending crew
	DefKinds []string `json:"def_kinds"` // defending specialists' kinds
	ShieldOn bool     `json:"shield_on"`
	Shield   float64  `json:"shield"`
	// DefCrew and Shield are estimated for the ship's arrival (TravelH hours
	// away: recharge and shipyard production); the values now are kept too.
	TravelH    float64 `json:"travel_h"`
	DefCrewNow int     `json:"def_crew_now"`
	ShieldNow  float64 `json:"shield_now"`
}

// Plan is a launch: crew and the specialists aboard (instance IDs and kinds).
type Plan struct {
	Crew    int      `json:"crew"`
	SpecIDs []int    `json:"spec_ids,omitempty"`
	Kinds   []string `json:"kinds,omitempty"`
	// outcome in the static fight
	Left      int `json:"left"`      // attacking crew left after capture
	Fireships int `json:"fireships"` // fireships consumed
	// Tags name why a plan is on the shortlist: crew_only, fewest_specialists,
	// least_crew, margin (still wins with 20% more defenders), pareto.
	Tags []string `json:"tags,omitempty"`
}

// Certificate is the oracle's answer for a Fight, with how complete it is.
type Certificate struct {
	// Status: exhaustive (every specialist multiset × every crew amount
	// 0..Avail was predicted), or budget_exceeded (only per-package
	// thresholds found by bisection, assuming wins are monotone in crew:
	// plans found are feasible, but nothing is certified).
	Status string `json:"status"`
	Domain string `json:"domain"`
	Calls  int    `json:"calls"`
	// Monotone: in the exhaustive domain, every package that wins at some
	// crew also wins at every larger crew up to Avail.
	Monotone bool `json:"monotone"`
	Feasible bool `json:"feasible"` // some plan captures the port with crew ≤ Avail
	// CrewOnly is the least crew that wins with no specialist (0 if none ≤ Avail).
	CrewOnly int `json:"crew_only"`
	// MinSpecs is the fewest specialists in a winning plan (-1 if none).
	MinSpecs int `json:"min_specs"`
	// MinCrew is the least crew in any winning plan (0 if none).
	MinCrew int `json:"min_crew"`
	// Packages: each specialist multiset (kinds, sorted) with the least
	// crew that wins with it (0 = never within Avail).
	Packages []PackageMin `json:"packages"`
	// Shortlist: undominated plans (crew, specialists, fireships) plus the
	// named choices.
	Shortlist []Plan `json:"shortlist"`
}

// PackageMin is a package's least winning crew.
type PackageMin struct {
	Kinds   []string `json:"kinds"`
	MinCrew int      `json:"min_crew"` // 0 = no crew amount up to Avail wins
}

// Budget bounds an exhaustive search: predictor calls.
const DefaultBudget = 3_000_000

// group is one kind's instances at the source.
type group struct {
	kind string
	ids  []int
}

func groups(f Fight) []group {
	byKind := map[string][]int{}
	for i, k := range f.Kinds {
		byKind[k] = append(byKind[k], f.SpecIDs[i])
	}
	var out []group
	for k, ids := range byKind {
		sort.Ints(ids)
		out = append(out, group{k, ids})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].kind < out[j].kind })
	return out
}

// multisets lists every package: count[i] instances of groups[i]. Instances
// of one kind at one port are interchangeable in a port fight, so a package
// is a multiset; the plan names the lowest IDs.
func multisets(gs []group) [][]int {
	out := [][]int{{}}
	for _, g := range gs {
		var next [][]int
		for _, c := range out {
			for n := 0; n <= len(g.ids); n++ {
				next = append(next, append(append([]int(nil), c...), n))
			}
		}
		out = next
	}
	return out
}

func kindsOf(gs []group, counts []int) ([]string, []int) {
	var kinds []string
	var ids []int
	for i, n := range counts {
		for j := 0; j < n; j++ {
			kinds = append(kinds, gs[i].kind)
			ids = append(ids, gs[i].ids[j])
		}
	}
	return kinds, ids
}

func countKind(kinds []string, k string) int {
	n := 0
	for _, x := range kinds {
		if x == k {
			n++
		}
	}
	return n
}

// Solve certifies a fight: every package × every crew amount when within
// budget, otherwise per-package bisection (uncertified).
func Solve(f Fight, budget int) Certificate {
	if budget <= 0 {
		budget = DefaultBudget
	}
	gs := groups(f)
	ms := multisets(gs)
	c := Certificate{Monotone: true, MinSpecs: -1}
	exhaustive := len(ms)*(f.Avail+1) <= budget
	if exhaustive {
		c.Status = "exhaustive"
	} else {
		c.Status = "budget_exceeded"
	}
	c.Domain = fmt.Sprintf("one launch from port %d at port %d; %d eligible specialists (%d packages) × crew 0..%d; static fight with the defenders as known",
		f.Source, f.Target, len(f.SpecIDs), len(ms), f.Avail)
	win := func(crew int, kinds []string) (bool, int) {
		c.Calls++
		r := engine.PredictPortFight(crew, kinds, f.DefCrew, f.DefKinds, f.ShieldOn, f.Shield)
		return r.AttackerWins, r.AttackerLeft
	}
	var plans []Plan
	for _, counts := range ms {
		kinds, ids := kindsOf(gs, counts)
		min := 0
		if exhaustive {
			seen := false
			for crew := 0; crew <= f.Avail; crew++ {
				w, _ := win(crew, kinds)
				if w && !seen {
					seen, min = true, crew
					if crew == 0 {
						min = 0
					}
				}
				if seen && !w {
					c.Monotone = false
				}
			}
			if seen && min == 0 {
				min = -1 // wins with no crew at all (marked; 0 means never)
			}
		} else if w, _ := win(f.Avail, kinds); w {
			lo, hi := -1, f.Avail // lo loses (or none), hi wins
			for hi-lo > 1 {
				mid := (lo + hi) / 2
				if w, _ := win(mid, kinds); w {
					hi = mid
				} else {
					lo = mid
				}
			}
			min = hi
			if min == 0 {
				min = -1
			}
		}
		crew := min
		if crew == -1 {
			crew = 0
		}
		c.Packages = append(c.Packages, PackageMin{Kinds: sortedCopy(kinds), MinCrew: min})
		if min != 0 {
			_, left := win(crew, kinds)
			plans = append(plans, Plan{Crew: crew, SpecIDs: ids, Kinds: kinds, Left: left, Fireships: countKind(kinds, engine.SpFireship)})
		}
	}
	if !exhaustive {
		c.Monotone = false // not established
	}
	c.Feasible = len(plans) > 0
	for _, p := range plans {
		if len(p.Kinds) == 0 {
			c.CrewOnly = p.Crew
			if p.Crew == 0 {
				c.CrewOnly = -1
			}
		}
		if c.MinSpecs < 0 || len(p.Kinds) < c.MinSpecs {
			c.MinSpecs = len(p.Kinds)
		}
		if c.MinCrew == 0 || p.Crew < c.MinCrew {
			c.MinCrew = p.Crew
		}
	}
	c.Shortlist = shortlist(f, plans, win)
	return c
}

// shortlist keeps the undominated plans (less crew, fewer specialists, fewer
// fireships) and names: crew_only, fewest_specialists (least crew among
// them), least_crew (fewest specialists among them), margin (least crew
// that still wins against 20% more defenders, fewest specialists).
func shortlist(f Fight, plans []Plan, win func(int, []string) (bool, int)) []Plan {
	if len(plans) == 0 {
		return nil
	}
	dominated := func(a, b Plan) bool { // b dominates a
		return b.Crew <= a.Crew && len(b.Kinds) <= len(a.Kinds) && b.Fireships <= a.Fireships &&
			(b.Crew < a.Crew || len(b.Kinds) < len(a.Kinds) || b.Fireships < a.Fireships)
	}
	var out []Plan
	for i, a := range plans {
		keep := true
		for j, b := range plans {
			if i != j && dominated(a, b) {
				keep = false
				break
			}
		}
		if keep {
			a.Tags = append(a.Tags, "pareto")
			out = append(out, a)
		}
	}
	tag := func(name string, better func(a, b Plan) bool, ok func(Plan) bool) {
		best := -1
		for i, p := range plans {
			if ok(p) && (best < 0 || better(p, plans[best])) {
				best = i
			}
		}
		if best < 0 {
			return
		}
		p := plans[best]
		for i := range out {
			if samePlan(out[i], p) {
				out[i].Tags = append(out[i].Tags, name)
				return
			}
		}
		p.Tags = []string{name}
		out = append(out, p)
	}
	all := func(Plan) bool { return true }
	tag("crew_only", func(a, b Plan) bool { return a.Crew < b.Crew }, func(p Plan) bool { return len(p.Kinds) == 0 })
	tag("fewest_specialists", func(a, b Plan) bool {
		return len(a.Kinds) < len(b.Kinds) || len(a.Kinds) == len(b.Kinds) && a.Crew < b.Crew
	}, all)
	tag("least_crew", func(a, b Plan) bool {
		return a.Crew < b.Crew || a.Crew == b.Crew && len(a.Kinds) < len(b.Kinds)
	}, all)
	// margin: against 20% more defenders, the cheapest plan that still wins
	strong := f
	strong.DefCrew = f.DefCrew + (f.DefCrew+4)/5
	var margin []Plan
	for _, p := range plans {
		for crew := p.Crew; crew <= f.Avail; crew++ {
			r := engine.PredictPortFight(crew, p.Kinds, strong.DefCrew, f.DefKinds, f.ShieldOn, f.Shield)
			if r.AttackerWins {
				q := p
				q.Crew, q.Left = crew, r.AttackerLeft
				margin = append(margin, q)
				break
			}
		}
	}
	best := -1
	for i, p := range margin {
		if best < 0 || len(p.Kinds) < len(margin[best].Kinds) || len(p.Kinds) == len(margin[best].Kinds) && p.Crew < margin[best].Crew {
			best = i
		}
	}
	if best >= 0 {
		p := margin[best]
		p.Tags = []string{"margin"}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Kinds) != len(out[j].Kinds) {
			return len(out[i].Kinds) < len(out[j].Kinds)
		}
		return out[i].Crew < out[j].Crew
	})
	return out
}

func samePlan(a, b Plan) bool {
	return a.Crew == b.Crew && strings.Join(sortedCopy(a.Kinds), ",") == strings.Join(sortedCopy(b.Kinds), ",")
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// Counterfactual is the fight re-solved with one change.
type Counterfactual struct {
	Change   string `json:"change"`
	Feasible bool   `json:"feasible"`
	MinCrew  int    `json:"min_crew"`  // least crew in any winning plan (0 = none)
	MinSpecs int    `json:"min_specs"` // fewest specialists (-1 = none)
	// DeltaCrew: extra crew the cheapest plan needs compared with the
	// unchanged fight (positive = harder).
	DeltaCrew int `json:"delta_crew"`
}

// Counterfactuals re-solve the fight without each specialist kind's instance
// (one at a time) and with the defenders changed, re-optimising everything
// else, so "essential" means essential to every plan, not just one.
func Counterfactuals(f Fight, base Certificate, budget int) []Counterfactual {
	var out []Counterfactual
	add := func(change string, g Fight) {
		c := Solve(g, budget)
		cf := Counterfactual{Change: change, Feasible: c.Feasible, MinCrew: c.MinCrew, MinSpecs: c.MinSpecs}
		if c.Feasible && base.Feasible {
			cf.DeltaCrew = c.MinCrew - base.MinCrew
		}
		out = append(out, cf)
	}
	seen := map[string]bool{}
	for i, k := range f.Kinds {
		if seen[k] {
			continue
		}
		seen[k] = true
		g := f
		g.SpecIDs = append(append([]int(nil), f.SpecIDs[:i]...), f.SpecIDs[i+1:]...)
		g.Kinds = append(append([]string(nil), f.Kinds[:i]...), f.Kinds[i+1:]...)
		add("without one "+k, g)
	}
	more := f
	more.DefCrew = f.DefCrew + (f.DefCrew+9)/10
	add("defenders +10%", more)
	if f.ShieldOn && f.Shield > 0 {
		sh := f
		sh.Shield = f.Shield * 1.25
		add("shield +25%", sh)
	}
	for _, k := range []string{engine.SpMarine, engine.SpGunner} {
		g := f
		g.DefKinds = append(append([]string(nil), f.DefKinds...), k)
		add("a defending "+k, g)
	}
	return out
}

// Essential lists the specialist kinds without which the fight can't be won
// at all (with any other package and crew).
func Essential(cfs []Counterfactual) []string {
	var out []string
	for _, c := range cfs {
		if strings.HasPrefix(c.Change, "without one ") && !c.Feasible {
			out = append(out, strings.TrimPrefix(c.Change, "without one "))
		}
	}
	return out
}

// KnifeEdge reports whether the cheapest plan barely wins: 2 crew or fewer
// left, or lost against 10% more defenders.
func KnifeEdge(f Fight, c Certificate) bool {
	if !c.Feasible {
		return false
	}
	for _, p := range c.Shortlist {
		if p.Crew != c.MinCrew {
			continue
		}
		if p.Left <= 2 {
			return true
		}
		more := f.DefCrew + (f.DefCrew+9)/10
		return !engine.PredictPortFight(p.Crew, p.Kinds, more, f.DefKinds, f.ShieldOn, f.Shield).AttackerWins
	}
	return false
}

// fighter reports whether a specialist kind acts in a port fight when
// carried by the attacker.
func fighter(kind string) bool {
	r := policy.RoleOf(kind)
	return r == policy.RoleCombat || r == policy.RoleAttacking
}
