package puzzle

import (
	"fmt"
	"math/rand"
	"sort"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
)

// oneShot plays the real agent at its first check-in only (the puzzle's
// decision), then idles, so the continuation shows that decision's result.
type oneShot struct {
	a    *diplomat.Agent
	done bool
}

func (o *oneShot) Setup(p int, rng *rand.Rand, cfg *engine.Config) { o.a.Setup(p, rng, cfg) }
func (o *oneShot) FirstCheckin() float64                           { return 0 }
func (o *oneShot) NextCheckin(float64) float64                     { return 1e9 }
func (o *oneShot) ChooseHire([]string) string                      { return "" }
func (o *oneShot) Act(obs *engine.Observation, ord *engine.Orders) {
	if !o.done {
		o.done = true
		o.a.Act(obs, ord)
	}
}

// Offered is one attack option the policy was offered at a target.
type Offered struct {
	Pick    int      `json:"pick"` // which attack decision of the check-in (0 = first)
	Target  int      `json:"target"`
	Src     int      `json:"src"`
	Crew    int      `json:"crew"`
	Kinds   []string `json:"kinds,omitempty"` // a planned package
	Chosen  bool     `json:"chosen"`
	P       float64  `json:"p"`       // the network's probability for it (temperature 1, whatever was played)
	Reaches bool     `json:"reaches"` // some legal completion of it (its package, or crew with specialists the escort may add) captures in the static fight
	Via     []string `json:"via,omitempty"`
}

// Result is the unchanged policy's play on one puzzle.
type Result struct {
	ID         string `json:"id"`
	Collection string `json:"collection"`
	Family     string `json:"family"`
	Type       string `json:"type"`
	Split      string `json:"split"`
	Feasible   bool   `json:"oracle_feasible"`
	// Coverage per target: reachable (an offered option, completed legally,
	// captures), offered_no_capture (the target was offered, but no
	// completion of what was offered captures), not_offered (the target
	// wasn't among the options on the policy's own path: other paths are
	// not explored, so this is not a proof of unreachability).
	Coverage []string  `json:"coverage"`
	Offered  []Offered `json:"offered"`
	// What the policy did: its launches this check-in (all targets).
	Launches   []Launch `json:"launches"`
	AtTargets  bool     `json:"launched_at_targets"` // at every objective target
	Elsewhere  bool     `json:"launched_elsewhere"`  // at some other port
	Solved     bool     `json:"solved"`              // capture: every target taken in the continuation; restraint: no launch at the target
	Executed   *bool    `json:"executed,omitempty"`  // its launches at the targets captured them (nil if none)
	ExtraCrew  int      `json:"extra_crew"`          // solved captures: crew sent beyond the least crew with no more specialists
	ExtraSpecs int      `json:"extra_specs"`         // specialists sent beyond the fewest needed
	Escort     []string `json:"escort,omitempty"`    // go-or-stay decisions at the sources ("kind: went/stayed")
	// Probs: how the attack head spread its probability (temperature 1) at
	// the first decision offering a target (else the first decision); nil
	// if it made no attack decision.
	Probs *DecisionProbs `json:"probs,omitempty"`
	// Trace: the decisions with EvalOptions.Trace (written separately).
	Trace []TraceDecision `json:"-"`
	Error string          `json:"error,omitempty"`
}

// DecisionProbs is one attack decision's probability mass by option kind.
type DecisionProbs struct {
	Pick    int     `json:"pick"`
	Options int     `json:"options"`  // "launch nothing" included
	Target  float64 `json:"p_target"` // options at the objective's targets
	Good    float64 `json:"p_good"`   // of which reach a capture (static fight)
	Hint    float64 `json:"p_hint"`   // the hint's option
	Reserve float64 `json:"p_reserve"`
	Package float64 `json:"p_package"`
	Noop    float64 `json:"p_noop"`
}

// EvalOptions change how the policy plays a puzzle, for diagnosis.
type EvalOptions struct {
	// AttackHint, when set, multiplies the attack head's hint input (see
	// arena.SetAttackHint); nil leaves it alone.
	AttackHint *float64
	// Trace records every attack decision of the actor's check-in with all
	// its options, network score parts and labels (Result.Trace). Labels
	// come from isolated clones; the traced play itself is unchanged.
	Trace bool
}

// Evaluate plays the policy (lineup l, greedy or sampled) on a certified
// puzzle at its decision boundary and classifies the outcome.
func Evaluate(p Puzzle, l arena.Lineup, seed int64, greedy bool, opts ...EvalOptions) Result {
	r := Result{ID: p.ID, Collection: p.Collection, Family: p.Family, Type: p.Input.Objective.Type, Split: p.Split}
	if p.Answer == nil {
		r.Error = "not certified"
		return r
	}
	r.Feasible = p.Answer.Feasible // engine-verified
	g, err := p.Rebuild()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	in := p.Input
	a := arena.AgentSeat(in.ActorName, l, nil, seed, greedy)
	targets := map[int]int{} // target port → objective index
	for i, t := range in.Objective.Targets {
		targets[t] = i
	}
	pick := 0
	probsAtTarget := false
	pol := arena.TacticsOf(a)
	if pol == nil {
		r.Error = "agent has no tactics policy"
		return r
	}
	var hint *float64
	tracing := false
	for _, o := range opts {
		if o.AttackHint != nil {
			hint = o.AttackHint
			arena.SetAttackHint(a, *o.AttackHint)
		}
		tracing = tracing || o.Trace
	}
	var raw []rawDecision // the decisions as played, for the trace
	var lastP []float64   // the attack head's probabilities at its latest decision
	if smp, ok := pol.Learner.(*learner.Sampler); ok {
		smp.Probe = func(h int, _ [][]float64, pr []float64, _ int) {
			if h == int(policy.HeadAttack) {
				lastP = append(lastP[:0], pr...)
			}
		}
	}
	pol.Trace = &policy.Trace{
		Attack: func(cands []policy.Candidate, chosen, apick int) {
			if tracing && len(lastP) == len(cands) {
				raw = append(raw, rawDecision{pick: apick, cands: cands, p: append([]float64(nil), lastP...), chosen: chosen})
			}
			var dp *DecisionProbs
			if len(lastP) == len(cands) {
				dp = &DecisionProbs{Pick: pick, Options: len(cands)}
				for i, c := range cands {
					f := c.Features
					switch {
					case c.Port < 0:
						dp.Noop += lastP[i]
					case len(f) > policy.FeatReserve && f[policy.FeatReserve] > 0:
						dp.Reserve += lastP[i]
					}
					if len(f) > policy.FeatPackage && f[policy.FeatPackage] > 0 && c.Port >= 0 {
						dp.Package += lastP[i]
					}
					if f[policy.FeatHint] > 0 && c.Port >= 0 {
						dp.Hint += lastP[i]
					}
				}
			}
			atTarget := false
			for i, c := range cands {
				if _, ok := targets[c.Port]; !ok {
					continue
				}
				atTarget = true
				o := Offered{Pick: pick, Target: c.Port, Src: c.Src, Crew: c.Need, Chosen: i == chosen}
				if dp != nil {
					o.P = lastP[i]
				}
				for _, id := range c.Specs {
					o.Kinds = append(o.Kinds, kindOf(g, id))
				}
				o.Reaches, o.Via = reaches(g, in.Actor, c)
				r.Offered = append(r.Offered, o)
				if dp != nil {
					dp.Target += o.P
					if o.Reaches {
						dp.Good += o.P
					}
				}
			}
			// keep the first decision, replaced once by the first offering a target
			if dp != nil && (r.Probs == nil || atTarget && !probsAtTarget) {
				r.Probs = dp
				probsAtTarget = atTarget
			}
			pick++
		},
		Escort: func(src, dest, id int, kind string, launch int, went bool) {
			if _, ok := targets[dest]; ok {
				w := "stayed"
				if went {
					w = "went"
				}
				r.Escort = append(r.Escort, kind+": "+w)
			}
		},
	}
	bots := make([]engine.Bot, len(g.Players))
	for i := range bots {
		bots[i] = idle{}
	}
	bots[in.Actor] = &oneShot{a: a}
	c := g.Clone(seed, bots)
	c.RecordOrders = true
	start := c.T
	c.Step()
	for _, o := range c.OrderLog {
		if o.P == in.Actor && o.Op == "launch" {
			r.Launches = append(r.Launches, Launch{Src: o.Src, Target: o.Target, Crew: o.Crew, SpecIDs: o.Specs})
		}
	}
	for c.Result == nil && c.T-start < in.Objective.Horizon {
		c.Step()
	}
	at := map[int]bool{}
	for _, l := range r.Launches {
		if _, ok := targets[l.Target]; ok {
			at[l.Target] = true
		} else {
			r.Elsewhere = true
		}
	}
	r.AtTargets = len(at) == len(targets)
	captured := true
	for _, t := range in.Objective.Targets {
		captured = captured && c.Ports[t].Owner == in.Actor
	}
	// coverage per target
	for _, t := range in.Objective.Targets {
		st := "not_offered"
		for _, o := range r.Offered {
			if o.Target == t {
				if o.Reaches {
					st = "reachable"
					break
				}
				st = "offered_no_capture"
			}
		}
		r.Coverage = append(r.Coverage, st)
	}
	if tracing {
		r.Trace = buildTrace(p, g, l, seed, greedy, hint, raw, pol)
	}
	if in.Objective.Type == "restraint" {
		r.Solved = len(at) == 0
		return r
	}
	r.Solved = captured
	if len(at) > 0 {
		ok := captured
		r.Executed = &ok
	}
	if r.Solved && len(p.Answer.Certs) == 1 {
		c0 := p.Answer.Certs[0]
		crew, specs := 0, 0
		for _, l := range r.Launches {
			if _, ok := targets[l.Target]; ok {
				crew += l.Crew
				specs += len(l.SpecIDs)
			}
		}
		r.ExtraSpecs = specs - max(0, c0.MinSpecs)
		best := -1
		for _, pm := range c0.Packages {
			if pm.MinCrew != 0 && len(pm.Kinds) <= specs && (best < 0 || max(0, pm.MinCrew) < best) {
				best = max(0, pm.MinCrew)
			}
		}
		if best >= 0 {
			r.ExtraCrew = crew - best
		}
	}
	return r
}

func kindOf(g *engine.Game, id int) string {
	for _, o := range g.Ports {
		for _, s := range o.Specs {
			if s.ID == id {
				return s.Kind
			}
		}
	}
	return "?"
}

// reaches reports whether an offered attack, completed legally, captures in
// the static fight (visible defenders at arrival): a planned package with
// its crew, or a crew-only option with any eligible specialists the escort
// head may add (it is asked about every non-global specialist at the
// source on an attack).
func reaches(g *engine.Game, actor int, c policy.Candidate) (bool, []string) {
	f, err := FightAt(g, actor, c.Src, c.Port, Visible)
	if err != nil {
		return false, nil
	}
	if len(c.Specs) > 0 {
		var kinds []string
		for _, id := range c.Specs {
			kinds = append(kinds, kindOf(g, id))
		}
		w := engine.PredictPortFight(c.Need, kinds, f.DefCrew, f.DefKinds, f.ShieldOn, f.Shield).AttackerWins
		return w, kinds
	}
	gs := groups(f)
	for _, counts := range multisets(gs) {
		kinds, _ := kindsOf(gs, counts)
		if engine.PredictPortFight(c.Need, kinds, f.DefCrew, f.DefKinds, f.ShieldOn, f.Shield).AttackerWins {
			return true, kinds
		}
	}
	return false, nil
}

// Report aggregates results by collection and family.
type Report struct {
	Checkpoint string `json:"checkpoint"`
	Greedy     bool   `json:"greedy"`
	// AttackHint is the factor on the attack head's hint input when one was
	// given (0 included); absent when the hint input was left alone.
	AttackHint *float64            `json:"attack_hint,omitempty"`
	Groups     []Group             `json:"groups"`
	Failures   map[string][]string `json:"failure_examples"`
	Results    []Result            `json:"results"`
}

// Group is one collection × family (or a total).
type Group struct {
	Collection  string `json:"collection"`
	Family      string `json:"family"`
	N           int    `json:"n"`
	Capture     int    `json:"capture_puzzles"`
	Feasible    int    `json:"oracle_feasible"`
	Reachable   int    `json:"coverage_reachable"`
	OfferedNo   int    `json:"coverage_offered_no_capture"`
	NotOffered  int    `json:"coverage_not_offered"`
	Solved      int    `json:"solved"`           // feasible capture puzzles solved
	SolvedReach int    `json:"solved_reachable"` // of the reachable ones
	Restraint   int    `json:"restraint_puzzles"`
	RestraintOK int    `json:"restraint_correct"`
	Launched    int    `json:"launched_at_targets"`
	ExecutedOK  int    `json:"launches_that_captured"`
	// Mean probabilities at the decision in Result.Probs: on feasible
	// capture puzzles, on options that capture (static fight), on options
	// at the targets, on the hint's option and on reserve attacks; on
	// restraint puzzles, on attacking the hopeless target.
	Decided     int     `json:"decided"` // feasible capture puzzles with an attack decision
	PGood       float64 `json:"mean_p_good"`
	PTarget     float64 `json:"mean_p_target"`
	PHint       float64 `json:"mean_p_hint"`
	PReserve    float64 `json:"mean_p_reserve"`
	RestDecided int     `json:"restraint_decided"`
	PBad        float64 `json:"mean_p_hopeless"`
	ExtraCrew   float64 `json:"mean_extra_crew"`
	ExtraSpecs  float64 `json:"mean_extra_specs"`
	Errors      int     `json:"errors"`
}

// Summarise builds the report's groups and failure examples.
func Summarise(rs []Result) ([]Group, map[string][]string) {
	byKey := map[[2]string]*Group{}
	get := func(c, f string) *Group {
		k := [2]string{c, f}
		if byKey[k] == nil {
			byKey[k] = &Group{Collection: c, Family: f}
		}
		return byKey[k]
	}
	fails := map[string][]string{}
	addFail := func(k, id string) {
		if len(fails[k]) < 6 {
			fails[k] = append(fails[k], id)
		}
	}
	solvedN := map[*Group]int{}
	for _, r := range rs {
		for _, g := range []*Group{get(r.Collection, r.Family), get(r.Collection, "all"), get("all", "all")} {
			g.N++
			if r.Error != "" {
				g.Errors++
				continue
			}
			if r.Type == "restraint" {
				g.Restraint++
				if r.Solved {
					g.RestraintOK++
				}
				if r.Probs != nil {
					g.RestDecided++
					g.PBad += r.Probs.Target
				}
				continue
			}
			g.Capture++
			if r.AtTargets {
				g.Launched++
				if r.Executed != nil && *r.Executed {
					g.ExecutedOK++
				}
			}
			if !r.Feasible {
				continue
			}
			g.Feasible++
			if r.Probs != nil {
				g.Decided++
				g.PGood += r.Probs.Good
				g.PTarget += r.Probs.Target
				g.PHint += r.Probs.Hint
				g.PReserve += r.Probs.Reserve
			}
			cov := "reachable"
			for _, c := range r.Coverage {
				if c != "reachable" {
					cov = c
				}
			}
			switch cov {
			case "reachable":
				g.Reachable++
			case "offered_no_capture":
				g.OfferedNo++
			default:
				g.NotOffered++
			}
			if r.Solved {
				g.Solved++
				if cov == "reachable" {
					g.SolvedReach++
				}
				g.ExtraCrew += float64(r.ExtraCrew)
				g.ExtraSpecs += float64(r.ExtraSpecs)
				solvedN[g]++
			}
		}
		if r.Error != "" {
			addFail("error", r.ID+": "+r.Error)
			continue
		}
		switch {
		case r.Type == "restraint" && !r.Solved:
			addFail("attacked although no capture was possible", r.ID)
		case r.Type == "capture" && r.Feasible && !r.Solved:
			k := "solvable, not solved: " + r.Coverage[0]
			if r.AtTargets {
				k += ", launched but failed"
			} else if r.Elsewhere {
				k += ", attacked elsewhere"
			} else {
				k += ", no attack"
			}
			addFail(k, r.ID)
		}
	}
	var out []Group
	for g, n := range solvedN {
		g.ExtraCrew /= float64(n)
		g.ExtraSpecs /= float64(n)
	}
	for _, g := range byKey {
		if g.Decided > 0 {
			d := float64(g.Decided)
			g.PGood, g.PTarget, g.PHint, g.PReserve = g.PGood/d, g.PTarget/d, g.PHint/d, g.PReserve/d
		}
		if g.RestDecided > 0 {
			g.PBad /= float64(g.RestDecided)
		}
	}
	for _, g := range byKey {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Collection != out[j].Collection {
			return out[i].Collection < out[j].Collection
		}
		return out[i].Family < out[j].Family
	})
	return out, fails
}

// Text renders a report's groups as a table. Denominators: "feas" are the
// capture puzzles some plan wins in the engine; "solved" counts those the
// policy captured, however (including targets it was never offered, taken
// by ships already under way or a later pick); "solv|rch" counts solves
// among puzzles where a winning option was offered ("reach", judged by the
// static fight). The p_* columns are mean probabilities (temperature 1) at
// the first attack decision offering a target: on options that win, on
// any option at the target, on the hint's option, on reserve attacks, and
// on restraint puzzles on attacking the hopeless target.
func (rep Report) Text() string {
	s := fmt.Sprintf("policy %s (%s)", rep.Checkpoint, map[bool]string{true: "greedy", false: "sampled"}[rep.Greedy])
	if rep.AttackHint != nil {
		s += fmt.Sprintf(", attack hint ×%g", *rep.AttackHint)
	}
	s += "\n"
	s += fmt.Sprintf("%-11s %-19s %4s | %5s %5s %5s %5s %6s | %8s %7s | %5s %5s | %6s %6s | %6s %6s %6s %6s %6s\n", "collection", "family", "n",
		"feas", "reach", "offNo", "notOf", "solved", "solv|rch", "restr", "launch", "captd", "+crew", "+spec",
		"p_good", "p_targ", "p_hint", "p_res", "p_hope")
	for _, g := range rep.Groups {
		s += fmt.Sprintf("%-11s %-19s %4d | %5d %5d %5d %5d %6d | %8s %7s | %5d %5d | %6.1f %6.1f | %6s %6s %6s %6s %6s\n", g.Collection, g.Family, g.N,
			g.Feasible, g.Reachable, g.OfferedNo, g.NotOffered, g.Solved, frac(g.SolvedReach, g.Reachable),
			frac(g.RestraintOK, g.Restraint), g.Launched, g.ExecutedOK, g.ExtraCrew, g.ExtraSpecs,
			pct(g.PGood, g.Decided), pct(g.PTarget, g.Decided), pct(g.PHint, g.Decided), pct(g.PReserve, g.Decided), pct(g.PBad, g.RestDecided))
	}
	s += "feas: capture puzzles some plan wins in the engine; solved: of feas, captured by any means; " +
		"solv|rch: solved where a winning option was offered; p_*: mean probability at the first decision offering a target\n"
	return s
}

func pct(p float64, n int) string {
	if n == 0 {
		return "–"
	}
	return fmt.Sprintf("%.3f", p)
}

func frac(a, b int) string {
	if b == 0 {
		return "–"
	}
	return fmt.Sprintf("%d/%d", a, b)
}
