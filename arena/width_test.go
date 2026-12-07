package arena

import (
	"context"
	"reflect"
	"testing"

	"tidebound/learner"
)

// A lineup widened to 64 units plays exactly as the original: benchmarks
// against a third lineup (both models, greedy, seat-swapped, mixed widths at
// one table) and the first training batch are identical.
func TestWidenedPlaysIdentically(t *testing.T) {
	brains := NewAgentBrains(learner.Config{})
	sp := &SelfPlay{Games: 4, Batch: 4, Parallel: 4, EvalEvery: -1, Cfg: cvCfg(), Seed: 7}
	if err := sp.Run(context.Background(), brains); err != nil { // nontrivial weights
		t.Fatal(err)
	}
	orig := LineupFrom(brains)
	for _, b := range brains {
		for _, tr := range []*learner.Trainer{b.Tactics, b.Diplomacy} {
			if _, err := tr.Widen(64); err != nil {
				t.Fatal(err)
			}
		}
	}
	wide := LineupFrom(brains)
	if wide.n["agent-3"].tac.Width != 64 || wide.n["agent-3"].dip.Width != 64 || wide.Hash() == orig.Hash() {
		t.Fatal("not widened")
	}
	ctx := context.Background()
	other := FreshLineup()
	a := Benchmark(ctx, orig, other, 3, 11, 4, cvCfg())
	b := Benchmark(ctx, wide, other, 3, 11, 4, cvCfg())
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("benchmarks differ: %+v vs %+v", a, b)
	}
	run := func(l Lineup, width int) *TrainStats {
		br := NewAgentBrains(learner.Config{})
		l.Into(br)
		st := &TrainStats{}
		sp := &SelfPlay{Games: 4, Batch: 4, Parallel: 4, EvalEvery: -1, Cfg: cvCfg(), Seed: 5, Stats: st}
		if err := sp.Run(ctx, br); err != nil {
			t.Fatal(err)
		}
		if w := br["agent-1"].Tactics.Snapshot().ActorWidth(); w != width {
			t.Fatalf("width %d after training, want %d", w, width)
		}
		return st
	}
	sa, sb := run(orig, 32), run(wide, 64)
	if sa.TacticsSteps != sb.TacticsSteps || sa.DiplomacySteps != sb.DiplomacySteps || sa.SimHours != sb.SimHours {
		t.Fatalf("first batch played differently: %+v vs %+v", sa, sb)
	}
	if sb.Health["tactics/capacity_new_update"] <= 0 || sb.Health["diplomacy/capacity_new_update"] <= 0 {
		t.Fatalf("no capacity telemetry: %v", sb.Health)
	}
}
