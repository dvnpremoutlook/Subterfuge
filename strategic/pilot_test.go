package strategic

import (
	"bytes"
	"math"
	"os"
	"reflect"
	"sort"
	"testing"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/policy"
)

func opt(class string) []float64 {
	x := make([]float64, len(policy.AttackFeatureNames))
	x[0] = 1
	switch class {
	case "hold":
		x[policy.FeatNoop] = 1
	case "reserve_crew":
		x[policy.FeatReserve] = 0.5
	case "package":
		x[policy.FeatPackage] = 1
	}
	return x
}

// The alternative chosen on the discovery reps is scored on the other reps
// only: one lucky on discovery and flat on confirmation shows no held-out
// uplift, however large its discovery advantage.
func TestDiscoveryConfirmationSeparation(t *testing.T) {
	rec := &Records{Header: Header{Schema: Schema, Reps: 16, Discovery: 8}}
	for s := 0; s < 6; s++ {
		id := string(rune('a' + s))
		rec.States = append(rec.States, &State{Kind: "state", ID: id, Source: s, Stratum: Strata[s%4], Baseline: 0, NoopOK: true,
			Options:    [][]float64{opt("crew"), opt("crew"), opt("crew"), opt("hold")},
			Candidates: []Candidate{{Option: 0, Reason: "baseline"}, {Option: 1, Reason: "top_p"}, {Option: 2, Reason: "random"}}})
		for r := 0; r < 16; r++ {
			lucky := 0.0
			if r < 8 {
				lucky = 1 // only on discovery reps
			}
			for o, rew := range []float64{0, lucky, 0.2} {
				rec.Runs = append(rec.Runs, Run{State: id, Source: s, Option: o, Rep: r, Out: arena.CVOutcome{Fired: true, Reward: rew}})
			}
		}
	}
	a := Analyse(rec, 200, 1)
	p := a.Primary[0]
	if p.States != 6 || p.Reward != 0 || p.RewardCI != [2]float64{0, 0} {
		t.Fatalf("held-out uplift %+v", p)
	}
	for _, s := range a.PerState {
		if s.Selected != 1 || s.DiscDiff != 1 || s.HeldOut != 0 {
			t.Fatalf("state %+v", s)
		}
	}
	if e := a.Exploratory[0]; e.Reward != 1 {
		t.Fatalf("exploratory %+v", e)
	}
	// an invalid continuation drops its pair, not the state
	rec.Runs[0].Out.Fired = false
	if b := Analyse(rec, 200, 1); b.Invalid != 1 || b.Primary[0].States != 6 {
		t.Fatalf("invalid handling: %+v", b.Primary[0])
	}
}

// Candidates follow the fixed rule: baseline, hold, most likely other,
// reserve, package, random; never duplicated, never more than asked, the
// same every time.
func TestChooseCandidates(t *testing.T) {
	d := policy.ForceDecision{Baseline: 2,
		Options: [][]float64{opt("crew"), opt("crew"), opt("crew"), opt("reserve_crew"), opt("package"), opt("crew"), opt("crew"), opt("hold")},
		P:       []float64{0.05, 0.25, 0.30, 0.02, 0.03, 0.04, 0.01, 0.30}}
	c := ChooseCandidates(d, 6, 9)
	want := []string{"baseline", "hold", "top_p", "reserve", "package", "random"}
	if len(c) != 6 {
		t.Fatalf("%+v", c)
	}
	seen := map[int]bool{}
	for i, x := range c {
		if x.Reason != want[i] || seen[x.Option] {
			t.Fatalf("%+v", c)
		}
		seen[x.Option] = true
	}
	if c[0].Option != 2 || c[1].Option != 7 || c[2].Option != 1 || c[3].Option != 3 || c[4].Option != 4 {
		t.Fatalf("%+v", c)
	}
	if !reflect.DeepEqual(c, ChooseCandidates(d, 6, 9)) {
		t.Fatal("not deterministic")
	}
	if len(ChooseCandidates(d, 20, 9)) != len(d.Options) {
		t.Fatal("not every option when there's room")
	}
}

// A small pilot end to end on untrained networks: every forced no-op
// reproduces its source game, every continuation is valid, results don't
// depend on how many run at once, and the records read back and analyse.
func TestPilotSmall(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 120
	l := arena.FreshLineup()
	run := func(par int) []byte {
		var buf bytes.Buffer
		o := Options{States: 4, MaxOpts: 3, Reps: 4, Seed: 7, Parallel: par, Strict: true}
		if err := Pilot(l, "untrained", cfg, o, &buf, t.Logf); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	a, b := run(1), run(4)
	path := t.TempDir() + "/p.jsonl"
	if err := os.WriteFile(path, a, 0o644); err != nil {
		t.Fatal(err)
	}
	ra, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, b, 0o644)
	rb, _ := Read(path)
	key := func(rs []Run) []string {
		var k []string
		for _, r := range rs {
			k = append(k, r.State+"/"+string(rune('0'+r.Option))+"/"+string(rune('0'+r.Rep))+"/"+r.Out.EndHash)
		}
		sort.Strings(k)
		return k
	}
	if !reflect.DeepEqual(key(ra.Runs), key(rb.Runs)) || len(ra.Runs) == 0 {
		t.Fatal("results depend on parallelism")
	}
	if len(ra.States) != 4 || ra.Header.Discovery != 2 {
		t.Fatalf("%d states, header %+v", len(ra.States), ra.Header)
	}
	for _, s := range ra.States {
		if !s.NoopOK || s.Candidates[0].Reason != "baseline" || s.Candidates[0].Option != s.Baseline {
			t.Fatalf("state %+v", s)
		}
	}
	want := 0
	for _, s := range ra.States {
		want += len(s.Candidates) * 4
	}
	an := Analyse(ra, 100, 1)
	if an.Invalid != 0 || an.StatesUsed != 4 || an.Runs != want || an.Unique < 2 || math.IsNaN(an.Primary[0].Reward) {
		t.Fatalf("%s", an.Text())
	}
	t.Log("\n" + an.Text())
	// the cap is enforced
	if err := Pilot(l, "x", cfg, Options{States: 100, MaxOpts: 6, Reps: 32}, &bytes.Buffer{}, t.Logf); err == nil {
		t.Fatal("cap not enforced")
	}
}

// The selection rule is fixed and repeatable; it falls back when a stratum
// is empty and says so.
func TestSelectState(t *testing.T) {
	mk := func(base int, h float64) decision {
		return decision{seat: 1, d: policy.ForceDecision{Baseline: base, Hour: h, Options: [][]float64{opt("crew"), opt("hold")}, P: []float64{0.5, 0.5}}}
	}
	decs := []decision{mk(0, 10), mk(1, 10), mk(0, 200)}
	d, s, fb, n, ok := SelectState(0, 1, decs, 300) // hold / early
	if !ok || s != "hold" || fb != "" || n != 1 || d.d.Baseline != 1 {
		t.Fatalf("%v %s %q %d", d, s, fb, n)
	}
	_, s, fb, _, ok = SelectState(2, 1, decs, 300) // package: none offered
	if !ok || s != "package" || fb == "" {
		t.Fatalf("%s %q", s, fb)
	}
	x, _, _, _, _ := SelectState(5, 1, decs, 300)
	y, _, _, _, _ := SelectState(5, 1, decs, 300)
	if !reflect.DeepEqual(x, y) {
		t.Fatal("not repeatable")
	}
}
