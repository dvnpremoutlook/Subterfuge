package arena

import (
	"context"
	"testing"

	"tidebound/learner"
)

// A run with the residual critic plays its first batch exactly as the
// control (the residual adds 0 until it learns, and play never reads it),
// learns the residual, and reports its telemetry.
func TestResidualTraining(t *testing.T) {
	run := func(res bool) (*TrainStats, map[string]*Brains) {
		brains := NewAgentBrains(learner.Config{})
		for _, b := range brains {
			b.Tactics.SetResidual(res)
			b.Diplomacy.SetResidual(res)
		}
		st := &TrainStats{}
		sp := &SelfPlay{Games: 4, Batch: 4, Parallel: 4, EvalEvery: -1, Cfg: cvCfg(), Seed: 5, Stats: st}
		if err := sp.Run(context.Background(), brains); err != nil {
			t.Fatal(err)
		}
		return st, brains
	}
	a, ab := run(false)
	b, bb := run(true)
	if a.TacticsSteps != b.TacticsSteps || a.DiplomacySteps != b.DiplomacySteps || a.SimHours != b.SimHours {
		t.Fatalf("the first batch played differently: %+v vs %+v", a, b)
	}
	if a.Health["tactics/explained_var"] != b.Health["tactics/explained_var"] || b.Health["tactics/explained_var"] != b.Health["tactics/explained_var_base"] {
		t.Fatal("a fresh residual changed the value estimates")
	}
	if _, ok := a.Health["tactics/res_grad_norm"]; ok || b.Health["tactics/res_grad_norm"] <= 0 || b.Health["diplomacy/res_grad_norm"] <= 0 {
		t.Fatalf("residual telemetry: %v", b.Health)
	}
	if a.NonFinite != 0 || b.NonFinite != 0 {
		t.Fatal("non-finite training signals")
	}
	for name, br := range bb {
		n := br.Tactics.Snapshot()
		if n.Res == nil || n.Validate(br.Tactics.Spec) != nil || br.Diplomacy.Snapshot().Res == nil {
			t.Fatalf("%s: residual missing or invalid", name)
		}
		if ab[name].Tactics.Snapshot().Res != nil {
			t.Fatal("control has a residual")
		}
	}
	// a snapshot lineup carries it (checkpoints, equal-time snapshots)
	if l := LineupFrom(bb); l.n["agent-1"].tac.Res == nil {
		t.Fatal("lineup lost the residual")
	}
}
