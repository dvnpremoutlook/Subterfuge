package puzzle

import (
	"sort"
)

// JointCert certifies a multi-order puzzle: one launch per target from the
// same source, sharing its specialists and crew (split force). Each fight is
// independent once its package and crew are chosen, so a joint plan is an
// assignment of every eligible specialist to one target or to staying, with
// each target's least winning crew for its package from the single-fight
// certificates; it is feasible when the crews add up to at most what the
// source can send. Exhaustive over assignments (by kind counts).
type JointCert struct {
	Status      string      `json:"status"` // exhaustive | single-fight certificate incomplete
	Assignments int         `json:"assignments"`
	Feasible    bool        `json:"feasible"`
	Shortlist   []JointPlan `json:"shortlist"`
}

// JointPlan is one launch per target.
type JointPlan struct {
	Launches []Launch `json:"launches"`
	Crew     int      `json:"crew"`
	Specs    int      `json:"specs"`
	Tags     []string `json:"tags"`
}

// SolveJoint certifies a split-force puzzle from its fights (same source).
func SolveJoint(fights []Fight, certs []Certificate) JointCert {
	j := JointCert{Status: "exhaustive"}
	if len(fights) < 2 {
		return j
	}
	for _, c := range certs {
		if c.Status != "exhaustive" {
			j.Status = "single-fight certificate incomplete"
		}
	}
	// least crew per (target, package by kind counts)
	gs := groups(fights[0])
	key := func(kinds []string) string {
		s := sortedCopy(kinds)
		out := ""
		for _, k := range s {
			out += k + ","
		}
		return out
	}
	mins := make([]map[string]int, len(fights))
	for t, c := range certs {
		mins[t] = map[string]int{}
		for _, p := range c.Packages {
			mins[t][key(p.Kinds)] = p.MinCrew
		}
	}
	avail := fights[0].Avail
	var plans []JointPlan
	// enumerate, per kind, how many go to target 0, target 1, … (two targets)
	var rec func(gi int, a, b []int)
	rec = func(gi int, a, b []int) {
		if gi == len(gs) {
			j.Assignments++
			ka, ia := kindsOf(gs, a)
			kb, ib := kindsOf(gs, b)
			ma, mb := mins[0][key(ka)], mins[1][key(kb)]
			if ma == 0 || mb == 0 {
				return
			}
			ca, cb := max(0, ma), max(0, mb)
			if ca+cb > avail {
				return
			}
			// the second package uses the instances after the first's
			ib = offsetIDs(gs, a, b)
			plans = append(plans, JointPlan{Crew: ca + cb, Specs: len(ka) + len(kb), Launches: []Launch{
				{Src: fights[0].Source, Target: fights[0].Target, Crew: ca, SpecIDs: ia},
				{Src: fights[1].Source, Target: fights[1].Target, Crew: cb, SpecIDs: ib}}})
			return
		}
		n := len(gs[gi].ids)
		for x := 0; x <= n; x++ {
			for y := 0; x+y <= n; y++ {
				rec(gi+1, append(append([]int(nil), a...), x), append(append([]int(nil), b...), y))
			}
		}
	}
	rec(0, nil, nil)
	j.Feasible = len(plans) > 0
	// undominated by (crew, specialists), plus least crew and fewest specialists
	sort.Slice(plans, func(i, k int) bool {
		if plans[i].Specs != plans[k].Specs {
			return plans[i].Specs < plans[k].Specs
		}
		return plans[i].Crew < plans[k].Crew
	})
	bestCrew := -1
	for i, p := range plans {
		dom := false
		for k, q := range plans {
			if k != i && q.Crew <= p.Crew && q.Specs <= p.Specs && (q.Crew < p.Crew || q.Specs < p.Specs) {
				dom = true
				break
			}
		}
		if !dom {
			p.Tags = []string{"pareto"}
			j.Shortlist = append(j.Shortlist, p)
		}
		if bestCrew < 0 || p.Crew < plans[bestCrew].Crew {
			bestCrew = i
		}
	}
	if len(j.Shortlist) > 0 {
		j.Shortlist[0].Tags = append(j.Shortlist[0].Tags, "fewest_specialists")
	}
	for i := range j.Shortlist {
		if j.Shortlist[i].Crew == plans[bestCrew].Crew {
			j.Shortlist[i].Tags = append(j.Shortlist[i].Tags, "least_crew")
			break
		}
	}
	return j
}

// offsetIDs gives package b the instances of each kind after those of a.
func offsetIDs(gs []group, a, b []int) []int {
	var ids []int
	for i, n := range b {
		for k := 0; k < n; k++ {
			ids = append(ids, gs[i].ids[a[i]+k])
		}
	}
	return ids
}
