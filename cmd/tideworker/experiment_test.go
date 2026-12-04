package main

import (
	"strings"
	"testing"
	"time"

	"tidebound/arena"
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
