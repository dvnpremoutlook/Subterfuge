package arena

import (
	"context"
	"math"
	"testing"

	"tidebound/engine"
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
