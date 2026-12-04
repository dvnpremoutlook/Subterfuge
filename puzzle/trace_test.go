package puzzle

import (
	"reflect"
	"testing"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/policy"
)

func certifiedRegression(t *testing.T) []Puzzle {
	t.Helper()
	var ps []Puzzle
	for _, p := range Regression() {
		if err := Certify(&p, Options{}); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
		ps = append(ps, p)
	}
	AssignSplits(ps)
	return ps
}

// Tracing observes the play without changing it; every traced decision's
// scores reconcile with its probabilities; labels are well formed.
func TestTraceParityAndReconcile(t *testing.T) {
	ps := certifiedRegression(t)
	recs := recordFresh(t, 2)
	mined := Mine(recs, MineOptions{EveryH: 24, Options: Options{Seed: 3}})
	for i := range mined {
		if Certify(&mined[i], Options{Seed: 3}) == nil && len(ps) < 16 {
			ps = append(ps, mined[i])
		}
	}
	AssignSplits(ps)
	decisions := 0
	for _, greedy := range []bool{true, false} {
		for _, p := range ps {
			r := Evaluate(p, arena.FreshLineup(), 7, greedy)
			rt := Evaluate(p, arena.FreshLineup(), 7, greedy, EvalOptions{Trace: true})
			tr := rt.Trace
			rt.Trace = nil
			if !reflect.DeepEqual(r, rt) {
				t.Fatalf("%s greedy=%v: tracing changed the result\n%+v\n%+v", p.ID, greedy, r, rt)
			}
			for _, d := range tr {
				decisions++
				if err := d.reconcile(); err != nil {
					t.Fatalf("%s pick %d: %v", p.ID, d.Pick, err)
				}
				if d.Split != p.Split || d.Lineage != p.Lineage || d.PuzzleID != p.ID {
					t.Fatalf("%s: provenance %+v", p.ID, d)
				}
				sel := 0
				for i, o := range d.Options {
					if o.Selected {
						sel++
						if i != d.Chosen {
							t.Fatalf("%s: selected %d, chosen %d", p.ID, i, d.Chosen)
						}
						// the chosen option replays the traced play exactly
						if o.Pipeline.Status == "unknown" && o.Pipeline.Why != "a target ends the actor's even if it launches nothing" {
							t.Fatalf("%s: chosen option diverged: %+v", p.ID, o.Pipeline)
						}
					}
					if len(o.Features) != 26 {
						t.Fatalf("%s: %d features", p.ID, len(o.Features))
					}
					for _, l := range []Label{o.StaticNoEscort, o.StaticBestEscort, o.EngineNoEscort, o.EngineBestEscort, o.Pipeline} {
						switch l.Status {
						case "win", "lose", "unknown", "n/a":
						default:
							t.Fatalf("%s: label %+v", p.ID, l)
						}
						if (o.Class == "hold") != (l.Status == "n/a") {
							t.Fatalf("%s: %s option labelled %+v", p.ID, o.Class, l)
						}
					}
					// an escort can only help
					if o.EngineNoEscort.Status == "win" && o.EngineBestEscort.Status == "lose" {
						t.Fatalf("%s: best escort below no escort", p.ID)
					}
				}
				if sel != 1 || d.Options[len(d.Options)-1].Class != "hold" {
					t.Fatalf("%s: %d selected, last option %s", p.ID, sel, d.Options[len(d.Options)-1].Class)
				}
			}
		}
	}
	if decisions == 0 {
		t.Fatal("no decisions traced")
	}
	t.Logf("%d decisions over %d puzzles", decisions, len(ps))
}

// reconcile catches a probability that doesn't follow from the scores.
func TestReconcileCatches(t *testing.T) {
	d := TraceDecision{Temp: 1, Options: []TraceOption{{Lin: 1, Score: 1, P: 0.5}, {Score: 0, P: 0.5}}}
	if d.reconcile() == nil {
		t.Fatal("bad probabilities passed")
	}
	d.Options[0].P, d.Options[1].P = 0.7310585786300049, 0.2689414213699951
	if err := d.reconcile(); err != nil {
		t.Fatal(err)
	}
	d.Options[0].Hidden = 0.1
	if d.reconcile() == nil {
		t.Fatal("bad score parts passed")
	}
}

// A ship of the actor's already on its way captures the target without any
// new launch: a clone with a hopeless launch at the target "captures" it, so
// without the baseline the label would credit the option. The engine labels
// are unknown instead.
func TestTraceAttribution(t *testing.T) {
	var pz *Puzzle
	ps := certifiedRegression(t)
	for i := range ps {
		if ps[i].Input.Objective.Type == "capture" && len(ps[i].Answer.Accepted) > 0 {
			pz = &ps[i]
			break
		}
	}
	if pz == nil {
		t.Fatal("no feasible capture fixture")
	}
	g, err := pz.Rebuild()
	if err != nil {
		t.Fatal(err)
	}
	actor, target := pz.Input.Actor, pz.Input.Objective.Targets[0]
	plan := pz.Answer.Accepted[0].Launches
	// launch the winning plan, step until it is at sea
	bots := make([]engine.Bot, len(g.Players))
	for i := range bots {
		bots[i] = idle{}
	}
	bots[actor] = &launcher{plans: plan}
	c := g.Clone(1, bots)
	for n := 0; n < 200; n++ {
		c.Step()
		atSea := false
		for _, s := range c.Ships {
			atSea = atSea || s.Owner == actor
		}
		if atSea {
			break
		}
	}
	if c.Ports[target].Owner == actor {
		t.Fatal("captured before the test could look")
	}
	h := pz.Input.Objective.Horizon
	if !ownedAfter(c, actor, nil, 5, h, target) {
		t.Fatal("the plan in flight doesn't capture")
	}
	// a one-crew launch from the actor's richest port at the target
	src, crew := -1, 0
	for _, o := range c.Ports {
		if o.Owner == actor && o.Crew > crew {
			src, crew = o.ID, o.Crew
		}
	}
	if src < 0 {
		t.Skip("no port left to launch from")
	}
	if v := Verify(c, actor, []Launch{{Src: src, Target: target, Crew: 1}}, 5, h); !(v.Accepted && len(v.Captured) == 1 && v.Captured[0]) {
		t.Skipf("the hopeless launch isn't credited here (%+v); nothing to guard", v)
	}
	ne, be := engineLabels(c, actor, policy.Candidate{Src: src, Port: target, Need: 1}, 5, h, true)
	if ne.Status != "unknown" || be.Status != "unknown" {
		t.Fatalf("pre-existing ship credited: %+v %+v", ne, be)
	}
}
