package arena

import (
	"context"
	"math"
	"testing"

	"tidebound/engine"
	"tidebound/learner"
)

// A lineup against itself is even: paired games swap seats, so every
// pair's place difference is exactly zero.
func TestBenchmarkSelfIsEven(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 100
	l := FreshLineup()
	r := Benchmark(context.Background(), l, l, 4, 1, 4, cfg)
	if r.Games != 8 || math.Abs(r.Diff) > 1e-9 || r.DiffLo > 0 || r.DiffHi < 0 {
		t.Fatalf("%+v", r)
	}
	again := Benchmark(context.Background(), l, l, 4, 1, 4, cfg)
	if again != r {
		t.Fatalf("same seed, different result: %+v vs %+v", r, again)
	}
}

func TestWilson(t *testing.T) {
	p, lo, hi := wilson(12, 24)
	if p != 0.5 || math.Abs(lo-0.314) > 0.005 || math.Abs(hi-0.686) > 0.005 {
		t.Fatalf("%v %v %v", p, lo, hi)
	}
}

// Pairs that always split 1-1 carry no information about who is better,
// yet look decisive game by game; the clustered interval stays honest the
// other way: pairs won 2-0 or 0-2 give a wider interval than independent
// games would.
func TestClusteredShare(t *testing.T) {
	var w, n []float64
	for i := 0; i < 50; i++ {
		if i%2 == 0 {
			w, n = append(w, 2), append(n, 2)
		} else {
			w, n = append(w, 0), append(n, 2)
		}
	}
	p, lo, hi := clusteredShare(w, n)
	_, wlo, whi := wilson(50, 100)
	if p != 0.5 || hi-lo <= whi-wlo {
		t.Fatalf("clustered %v [%v,%v] should be wider than wilson [%v,%v]", p, lo, hi, wlo, whi)
	}
}

// Into puts a lineup's networks back as every agent's next version.
func TestLineupInto(t *testing.T) {
	brains := NewAgentBrains(learner.Config{})
	start := LineupFrom(brains)
	before := brains["agent-2"].Diplomacy.Snapshot()
	before.Heads[0].Lin[0] = 42 // pretend training moved it
	brains["agent-2"].Diplomacy.Restore(before)
	start.Into(brains)
	after := brains["agent-2"].Diplomacy.Snapshot()
	if after.Heads[0].Lin[0] == 42 || after.Version != 2 {
		t.Fatalf("lin %v version %d", after.Heads[0].Lin[0], after.Version)
	}
}
