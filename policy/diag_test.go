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
	d.Add(opts, []float64{0.5, 0.1, 0.2, 0.2}, 2, 0)
	d.Add(opts[:1], []float64{1}, 0, 1) // one option: not a decision
	out := map[string]float64{}
	d.Metrics(out, "att_", 1)
	want := map[string]float64{"att_decisions": 1, "att_options": 4, "att_p_hint": 0.5, "att_hint_taken": 0,
		"att_res_dec": 1, "att_p_res": 0.3, "att_res_taken": 1, "att_res_rank": 2, "att_res_gap": math.Log(0.2 / 0.5),
		"att_p_pkg": 0.2, "att_pkg_taken": 1, "att_p_noop": 0.2, "att_noop_taken": 0, "att_p_res_early": 0.3,
		"att_singles": 1, "att_first_decisions": 1, "att_later_singles": 1, "att_noop_argmax": 0, "att_p_noop_attack_hinted": 0.2,
		"att_opt_crew": 1, "att_opt_pkg": 1, "att_opt_res": 2,
		"att_entropy": -(0.5*math.Log(0.5) + 0.1*math.Log(0.1) + 2*0.2*math.Log(0.2)) / math.Log(4)}
	for k, v := range want {
		if math.Abs(out[k]-v) > 1e-12 {
			t.Errorf("%s = %v, want %v", k, out[k], v)
		}
	}
	if _, ok := out["att_p_res_late"]; ok {
		t.Error("a phase with no decisions has no rate")
	}
	if out["att_later_decisions"] != 0 || out["att_later_singles"] != 1 {
		t.Error("later picks had one single-option decision and no choice")
	}
	// hold hinted: launching nothing marked by the hint
	var h AttackDiag
	hold := [][]float64{attackOpt(nil), attackOpt(map[int]float64{FeatNoop: 1, FeatHint: 1})}
	h.Add(hold, []float64{0.3, 0.7}, 1, 0)
	m := map[string]float64{}
	h.Metrics(m, "", 0)
	if m["hold_hinted"] != 1 || m["p_noop_hold_hinted"] != 0.7 || m["noop_argmax"] != 1 || m["opt_crew"] != 1 {
		t.Fatalf("%v", m)
	}
}
