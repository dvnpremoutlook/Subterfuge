package policy

import (
	"math"
	"testing"
)

func attackOpt(set map[int]float64) []float64 {
	o := make([]float64, len(AttackFeatureNames))
	o[0] = 1
	for k, v := range set {
		o[k] = v
	}
	return o
}

// AttackDiag counts decisions, not options, and splits probability by kind.
func TestAttackDiag(t *testing.T) {
	var d AttackDiag
	opts := [][]float64{
		attackOpt(map[int]float64{FeatHint: 1, FeatHour: 0.1}),
		attackOpt(map[int]float64{FeatReserve: 0.5, FeatHour: 0.1}),
		attackOpt(map[int]float64{FeatReserve: 0.25, FeatPackage: 1, FeatHour: 0.1}),
		attackOpt(map[int]float64{FeatNoop: 1, FeatHour: 0.1}),
	}
	d.Add(opts, []float64{0.5, 0.1, 0.2, 0.2}, 2)
	d.Add(opts[:1], []float64{1}, 0) // one option: not a decision
	out := map[string]float64{}
	d.Metrics(out, "att_", 1)
	want := map[string]float64{"att_decisions": 1, "att_options": 4, "att_p_hint": 0.5, "att_hint_taken": 0,
		"att_res_dec": 1, "att_p_res": 0.3, "att_res_taken": 1, "att_res_rank": 2, "att_res_gap": math.Log(0.2 / 0.5),
		"att_p_pkg": 0.2, "att_pkg_taken": 1, "att_p_noop": 0.2, "att_noop_taken": 0, "att_p_res_early": 0.3}
	for k, v := range want {
		if math.Abs(out[k]-v) > 1e-12 {
			t.Errorf("%s = %v, want %v", k, out[k], v)
		}
	}
	if _, ok := out["att_p_res_late"]; ok {
		t.Error("a phase with no decisions has no rate")
	}
}
