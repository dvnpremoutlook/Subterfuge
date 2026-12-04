package puzzle

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"tidebound/arena"
	"tidebound/engine"
)

// The regression fixtures certify as the engine says: A/B/C need 6/7/5
// specialists at their crew, the restraint case has no capture, and every
// accepted plan captures in an engine continuation.
func TestRegressionFixtures(t *testing.T) {
	want := map[string]int{"reg-A-six-essential": 6, "reg-B-seven-essential": 7, "reg-C-five-essential-fireship": 5}
	ps := Regression()
	if len(ps) != 8 {
		t.Fatalf("%d fixtures", len(ps))
	}
	for i := range ps {
		p := &ps[i]
		if err := Certify(p, Options{}); err != nil {
			t.Fatalf("%s: %v", p.ID, err)
		}
		a := p.Answer
		c := a.Certs[0]
		if c.Status != "exhaustive" {
			t.Errorf("%s: %s", p.ID, c.Status)
		}
		if n, ok := want[p.ID]; ok && (c.MinSpecs != n || c.CrewOnly != 0) {
			t.Errorf("%s: min specialists %d (want %d), crew-only %d", p.ID, c.MinSpecs, n, c.CrewOnly)
		}
		if p.Input.Objective.Type == "restraint" && (c.Feasible || len(a.Accepted) > 0) {
			t.Errorf("%s: restraint fixture is feasible", p.ID)
		}
		for _, ap := range a.Accepted {
			ok := ap.Engine.Accepted
			for _, c := range ap.Engine.Captured {
				ok = ok && c
			}
			if !ok {
				t.Errorf("%s: accepted plan %+v failed in the engine: %+v", p.ID, ap.Launches, ap.Engine)
			}
		}
		fmt.Printf("%-34s %-9s feasible=%v minSpecs=%d minCrew=%d crewOnly=%d accepted=%d essential=%v knife=%v\n",
			p.ID, p.Input.Objective.Type, c.Feasible, c.MinSpecs, c.MinCrew, c.CrewOnly, len(a.Accepted), a.Essential, a.KnifeEdge)
		if a.Joint != nil {
			fmt.Printf("   joint: %s, %d assignments, feasible %v, %d plans\n", a.Joint.Status, a.Joint.Assignments, a.Joint.Feasible, len(a.Joint.Shortlist))
		}
	}
}

// The exhaustive oracle finds the cheapest plan the engine agrees with, and
// counterfactuals re-solve (essential = no plan at all without it).
func TestSolveAndCounterfactuals(t *testing.T) {
	f := Fight{Source: 0, Target: 1, Avail: 30, SpecIDs: []int{1, 2, 3}, Kinds: []string{"gunner", "gunner", "bosun"}, DefCrew: 35}
	c := Solve(f, 0)
	if c.Status != "exhaustive" || !c.Feasible || c.CrewOnly != 0 || !c.Monotone {
		t.Fatalf("%+v", c)
	}
	// 2 gunners kill 16: 19 defenders; with a bosun the attackers gain 25% of their crew
	if c.MinCrew > 20 {
		t.Fatalf("min crew %d", c.MinCrew)
	}
	cf := Counterfactuals(f, c, 0)
	if len(cf) == 0 || cf[0].Change != "without one bosun" && cf[0].Change != "without one gunner" {
		t.Fatalf("%+v", cf)
	}
	for _, x := range cf {
		if x.Feasible && x.MinCrew < c.MinCrew {
			t.Fatalf("removing something made it cheaper: %+v", x)
		}
	}
}

// Records rebuild exactly; puzzles round-trip through the file and its
// records sidecar; mining is deterministic; evaluation runs on certified
// puzzles with untrained networks.
func TestRecordMineEvaluate(t *testing.T) {
	recs := recordFresh(t, 4)
	mo := MineOptions{EveryH: 24, Options: Options{Seed: 3}}
	a, b := Mine(recs, mo), Mine(recs, mo)
	if len(a) != len(b) {
		t.Fatal("mining not deterministic")
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Fatal("mining not deterministic")
		}
	}
	ps := append(a, Regression()...)
	var ok []Puzzle
	for i := range ps {
		if err := Certify(&ps[i], Options{Seed: 3}); err == nil {
			ok = append(ok, ps[i])
		}
	}
	AssignSplits(ok)
	path := t.TempDir() + "/p.jsonl"
	if err := Write(path, ok); err != nil {
		t.Fatal(err)
	}
	back, err := Read(path)
	if err != nil || len(back) != len(ok) {
		t.Fatalf("%d of %d read back: %v", len(back), len(ok), err)
	}
	for i := range back {
		g, err := back[i].Rebuild()
		if err != nil || g.StateHash() != ok[i].Input.StateHash {
			t.Fatalf("%s rebuilds differently: %v", back[i].ID, err)
		}
	}
	for _, p := range back[:min(6, len(back))] {
		r := Evaluate(p, arena.FreshLineup(), 1, true)
		if r.Error != "" || len(r.Coverage) != len(p.Input.Objective.Targets) {
			t.Fatalf("%s: %+v", p.ID, r)
		}
		if d := r.Probs; d != nil {
			sum := d.Target + d.Noop
			if d.Good > d.Target+1e-12 || d.Hint > 1+1e-12 || d.Reserve+d.Noop > 1+1e-9 || sum > 1+1e-9 || d.Options < 2 {
				t.Fatalf("%s: probabilities %+v", p.ID, d)
			}
		}
		// factor 1 plays exactly as without it
		one := 1.0
		same := Evaluate(p, arena.FreshLineup(), 1, true, EvalOptions{AttackHint: &one})
		if !reflect.DeepEqual(same, r) {
			t.Fatalf("%s: attack hint ×1 changed the result", p.ID)
		}
	}
}

// An edit that adds specialists beyond the hire offers is not plausible.
func TestPlausible(t *testing.T) {
	recs := recordFresh(t, 1)
	g0 := recs[0].Rebuild(60)
	if bad := Plausible(g0, g0, nil); len(bad) != 0 {
		t.Fatalf("a real position isn't plausible: %v", bad)
	}
	g := recs[0].Rebuild(60)
	home := -1
	for _, o := range g.Ports {
		if o.Owner == 0 {
			home = o.ID
			break
		}
	}
	var edits []Edit
	for i := 0; i < g.OffersMade(0)+3; i++ {
		edits = append(edits, Edit{Op: "add_spec", Port: home, Owner: 0, Kind: "gunner"})
	}
	if err := ApplyEdits(g, edits); err != nil {
		t.Fatal(err)
	}
	if bad := Plausible(g0, g, edits); len(bad) == 0 {
		t.Fatal("too many specialists passed")
	}
}

func recordFresh(t *testing.T, n int) []arena.GameRecord {
	t.Helper()
	var out []arena.GameRecord
	for i := 0; i < n; i++ {
		names := arena.AgentNames()
		bots := make([]engine.Bot, len(names))
		for p, nm := range names {
			bots[p] = arena.AgentSeat(nm, arena.FreshLineup(), nil, int64(i*31+p), false)
		}
		cfg := engine.DefaultConfig()
		cfg.MaxHours = 120
		g := engine.New(bots, int64(500+i), cfg, names)
		g.RecordOrders = true
		g.Run()
		out = append(out, arena.RecordOf(g))
	}
	return out
}

// An explicit attack hint factor of 0 is written and shown; an unset one is
// absent.
func TestReportHintZero(t *testing.T) {
	zero := 0.0
	b, _ := json.Marshal(Report{AttackHint: &zero})
	if !strings.Contains(string(b), `"attack_hint":0`) || !strings.Contains(Report{AttackHint: &zero}.Text(), "attack hint ×0") {
		t.Fatalf("zero factor lost: %s", b)
	}
	b, _ = json.Marshal(Report{})
	if strings.Contains(string(b), "attack_hint") || strings.Contains(Report{}.Text(), "attack hint") {
		t.Fatalf("unset factor shown: %s", b)
	}
}
