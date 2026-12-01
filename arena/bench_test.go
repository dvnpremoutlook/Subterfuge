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

func TestHintHeadsAndOptions(t *testing.T) {
	if _, err := HintHeads([]string{"nope"}); err == nil {
		t.Fatal("unknown head accepted")
	}
	h, err := HintHeads([]string{"escort", "stance"})
	if err != nil || len(h[0]) != 1 || len(h[1]) != 1 {
		t.Fatalf("%v %v", h, err)
	}
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	l := FreshLineup()
	// both sides with the same options: still exactly even
	r := Benchmark(context.Background(), l, l, 2, 3, 4, cfg, BenchOptions{PersonaA: "loyal", PersonaB: "loyal", HintsA: h, HintsB: h})
	if r.Games != 4 || math.Abs(r.Diff) > 1e-9 {
		t.Fatalf("%+v", r)
	}
}

// A run with frozen lineups in the league plays and learns.
func TestFixedLeague(t *testing.T) {
	brains := NewAgentBrains(learner.Config{})
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	ups := 0
	sp := &SelfPlay{Games: 16, Batch: 8, Parallel: 4, Seed: 9, Cfg: cfg, Fixed: []Lineup{FreshLineup()}, FixedShare: 1,
		OnUpdate: func(u []Update, _ map[string]float64) error { ups++; return nil }}
	if err := sp.Run(context.Background(), brains); err != nil || ups != 2 {
		t.Fatal(err, ups)
	}
}
