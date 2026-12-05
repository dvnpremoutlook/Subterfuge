package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"tidebound/arena"
	"tidebound/learner"
)

// The screen reads the treatment's side whichever side it played.
func TestScreen(t *testing.T) {
	r := arena.BenchResult{Share: 0.45, ShareLo: 0.40, ShareHi: 0.50, Diff: -0.05, DiffLo: -0.1, DiffHi: 0}
	s := screen("equal games", "scenario 0.1", "scenario 0", r, false) // treatment was B: 55%
	if s.Share != 0.55 || s.ShareLo != 0.5 || s.ShareHi != 0.6 || s.Diff != 0.05 || s.DiffLo != 0 || s.DiffHi != 0.1 {
		t.Fatalf("%+v", s)
	}
	if !strings.HasPrefix(s.Verdict, "promote") {
		t.Fatal(s.Verdict)
	}
	if s := screen("equal games", "t", "c", r, true); !strings.HasPrefix(s.Verdict, "stop") {
		t.Fatal(s.Verdict)
	}
	r = arena.BenchResult{Share: 0.53, ShareLo: 0.49, ShareHi: 0.57, Diff: -0.01}
	if s := screen("equal games", "t", "c", r, true); !strings.HasPrefix(s.Verdict, "stop") || !strings.Contains(s.Verdict, "includes 50%") {
		t.Fatal(s.Verdict) // +3 points but a negative place difference
	}
	if s := screen("equal wall time", "t", "c", r, true); !strings.HasPrefix(s.Verdict, "supporting") {
		t.Fatal(s.Verdict)
	}
}

// An arm's networks at a wall time are the last snapshot taken by then.
func TestArmAt(t *testing.T) {
	a := &arm{snaps: []armSnap{{time.Hour, 100, arena.Lineup{}}, {2 * time.Hour, 200, arena.Lineup{}}}}
	if _, ok := a.at(time.Minute); ok {
		t.Fatal("a snapshot before the first")
	}
	if s, _ := a.at(90 * time.Minute); s.games != 100 {
		t.Fatal(s.games)
	}
	if s, _ := a.at(3 * time.Hour); s.games != 200 {
		t.Fatal(s.games)
	}
}

// Equal-weight means combine the benchmarks' intervals as independent.
func TestMeanCI(t *testing.T) {
	m, lo, hi := meanCI([]float64{0.5, 0.6}, []float64{0.45, 0.55}, []float64{0.55, 0.65})
	// each SE = 0.05/1.96; mean SE = sqrt(2)·SE/2
	want := 1.96 * (math.Sqrt(2) * 0.05 / 1.96) / 2
	if math.Abs(m-0.55) > 1e-12 || math.Abs(hi-m-want) > 1e-12 || math.Abs(m-lo-want) > 1e-12 {
		t.Fatal(m, lo, hi)
	}
}

// The multiplier scales every trainer's step size, nothing else, and goes
// back to the base.
func TestScaleLR(t *testing.T) {
	agents := arena.NewAgentBrains(learner.Config{})
	base := map[*learner.Trainer]float64{}
	for _, b := range agents {
		base[b.Tactics], base[b.Diplomacy] = b.Tactics.Cfg.LR, b.Diplomacy.Cfg.LR
	}
	one, err := scaleLR(agents, base, 1)
	if err != nil || one["tactics"].LR != 3e-3 || one["diplomacy"].LR != 3e-3 {
		t.Fatalf("%v %+v", err, one)
	}
	two, err := scaleLR(agents, base, 2)
	if err != nil {
		t.Fatal(err)
	}
	for fam, c := range two {
		want := one[fam]
		want.LR *= 2
		if c != want {
			t.Fatalf("%s: %+v, want %+v", fam, c, want)
		}
	}
	for _, b := range agents {
		if b.Tactics.Cfg.LR != 6e-3 || b.Diplomacy.Cfg.LR != 6e-3 {
			t.Fatal("a trainer wasn't scaled")
		}
	}
	if back, _ := scaleLR(agents, base, 0); back["tactics"] != one["tactics"] {
		t.Fatal("not restored")
	}
}
