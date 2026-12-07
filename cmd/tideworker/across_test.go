package main

import (
	"math"
	"strings"
	"testing"

	"tidebound/arena"
)

func seedRes(k int, share, diff, panelPlace float64, harm bool) expSeedResult {
	r := expSeedResult{Seed: k, Share: share, Diff: diff, TimeBasis: "equal wall time", TimeShare: share, TimeDiff: diff,
		PanelShare: 0, PanelPlace: panelPlace, Anchors: map[string]expContrast{"v9000": {PlaceDiff: -0.01, PlaceHi: 0.01}}}
	if harm {
		r.Anchors["v9000"] = expContrast{PlaceDiff: -0.05, PlaceLo: -0.08, PlaceHi: -0.02}
	}
	return r
}

// The three-seed screen: means and seed majorities, each seed weighted
// equally, and the held-out and stability rules.
func TestSummariseAcross(t *testing.T) {
	pass := []expSeedResult{seedRes(1, 0.55, 0.03, 0, false), seedRes(2, 0.56, 0.02, 0, false), seedRes(3, 0.47, -0.01, 0, false)}
	x := summariseAcross("critic residual", "critic base", pass, nil, nil, false)
	if !strings.HasPrefix(x.Verdict, "pass the screen") || x.Favouring != 2 {
		t.Fatalf("%s (%d favour)", x.Verdict, x.Favouring)
	}
	if math.Abs(x.Share.Mean-0.5267) > 1e-3 || x.Share.Min != 0.47 || x.Share.Max != 0.56 || x.Share.SD <= 0 {
		t.Fatalf("share %+v", x.Share)
	}
	// t interval with df 2: mean ± 4.303·SD/√3
	if h := 4.303 * x.Share.SD / math.Sqrt(3); math.Abs(x.Share.THi-x.Share.Mean-h) > 1e-9 {
		t.Fatalf("t interval %+v", x.Share)
	}
	// one great seed can't carry a mean that only it favours
	lucky := []expSeedResult{seedRes(1, 0.66, 0.08, 0, false), seedRes(2, 0.49, -0.01, 0, false), seedRes(3, 0.48, -0.01, 0, false)}
	if x := summariseAcross("t", "c", lucky, nil, nil, false); !strings.Contains(x.Verdict, "fail (rules 2)") {
		t.Fatal(x.Verdict)
	}
	// held-out harm
	if x := summariseAcross("t", "c", []expSeedResult{seedRes(1, 0.55, 0.03, -0.02, false), seedRes(2, 0.56, 0.02, -0.02, false),
		seedRes(3, 0.55, 0.02, -0.02, false)}, nil, nil, false); !strings.Contains(x.Verdict, "fail (rules 4)") {
		t.Fatal(x.Verdict)
	}
	if x := summariseAcross("t", "c", []expSeedResult{seedRes(1, 0.55, 0.03, 0, true), seedRes(2, 0.56, 0.02, 0, true),
		seedRes(3, 0.55, 0.02, 0, false)}, nil, nil, false); !strings.HasPrefix(x.Verdict, "pass held for review") || x.RepeatedHarm[0] != "v9000" {
		t.Fatal(x.Verdict)
	}
	// a stopped treatment arm fails; a failed control is incomplete
	if x := summariseAcross("t", "c", pass[:2], []string{"t, seed 3"}, nil, false); !strings.Contains(x.Verdict, "fail (rules 5)") {
		t.Fatal(x.Verdict)
	}
	if x := summariseAcross("t", "c", pass[:2], nil, []string{"c, seed 3"}, false); !strings.HasPrefix(x.Verdict, "incomplete") {
		t.Fatal(x.Verdict)
	}
	// from the capacity experiment on, a stopped control fails rule 5 too
	if x := summariseAcross("t", "c", pass[:2], nil, []string{"c, seed 3"}, true); !strings.Contains(x.Verdict, "fail (rules 5)") {
		t.Fatal(x.Verdict)
	}
	if r := acrossRuleFor(true); !strings.Contains(r, "every treatment and control arm completed") || r == acrossRule {
		t.Fatal(r)
	}
}

func TestContrast(t *testing.T) {
	a := arena.BenchResult{Share: 0.55, ShareLo: 0.53, ShareHi: 0.57, Diff: 0.05, DiffLo: 0.03, DiffHi: 0.07}
	b := arena.BenchResult{Share: 0.50, ShareLo: 0.48, ShareHi: 0.52, Diff: 0.01, DiffLo: -0.01, DiffHi: 0.03}
	c := contrast(a, b)
	h := 1.96 * math.Sqrt(2) * 0.02 / 1.96
	if math.Abs(c.ShareDiff-0.05) > 1e-12 || math.Abs(c.ShareHi-c.ShareDiff-h) > 1e-12 || math.Abs(c.PlaceDiff-0.04) > 1e-12 {
		t.Fatalf("%+v", c)
	}
}
