package arena

import (
	"context"
	"math"
	"reflect"
	"testing"

	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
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

// An attack hint factor of 1 changes nothing; another factor changes play,
// and only on the side it is given to.
func TestBenchAttackHint(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 100
	l := FreshLineup()
	one, half := 1.0, 0.0
	base := Benchmark(context.Background(), l, l, 3, 2, 4, cfg)
	same := Benchmark(context.Background(), l, l, 3, 2, 4, cfg, BenchOptions{AttackHintA: &one, AttackHintB: &one})
	if same != base {
		t.Fatalf("factor 1 changed the games: %+v vs %+v", same, base)
	}
	diff := Benchmark(context.Background(), l, l, 3, 2, 4, cfg, BenchOptions{AttackHintA: &half})
	if diff == base {
		t.Fatal("hiding side A's attack hint changed nothing")
	}
}

// The attack diagnosis is read-only and repeatable, and hiding the hint
// moves probability away from the hint's option.
func TestAttackDiagnosis(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 100
	l := FreshLineup()
	a, _, _ := AttackDiagnosis(context.Background(), l, 4, 1, 4, cfg, nil)
	b, _, _ := AttackDiagnosis(context.Background(), l, 4, 1, 4, cfg, nil)
	if a["att_decisions"] == 0 || a["att_p_hint"] != b["att_p_hint"] {
		t.Fatalf("%v vs %v", a, b)
	}
	zero := 0.0
	c, _, _ := AttackDiagnosis(context.Background(), l, 4, 1, 4, cfg, &zero)
	if c["att_p_hint"] >= a["att_p_hint"] {
		t.Fatalf("hint hidden: p_hint %v, plain %v", c["att_p_hint"], a["att_p_hint"])
	}
	t.Logf("p_hint %.3f -> %.3f with the hint hidden; p_res %.3f -> %.3f", a["att_p_hint"], c["att_p_hint"], a["att_p_res"], c["att_p_res"])
}

// Re-ranking by the network's own order changes nothing; by a probe it
// changes attacks but never holds, and a fail-closed check refuses bad specs.
func TestBenchAttackRank(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 100
	l := FreshLineup()
	base := Benchmark(context.Background(), l, l, 3, 2, 4, cfg)
	same := Benchmark(context.Background(), l, l, 3, 2, 4, cfg, BenchOptions{AttackRankB: &AttackRank{Mode: policy.RankPolicy}})
	rs := same.RankB
	same.RankB = nil
	if !reflect.DeepEqual(same, base) {
		t.Fatalf("the network's own order changed the games:\n%+v\n%+v", same, base)
	}
	if rs == nil || rs.Eligible == 0 || rs.Changed != 0 || rs.HoldKept == 0 || rs.TopAgree != rs.Eligible || rs.MissingP != 0 {
		t.Fatalf("policy-order stats %+v", rs)
	}
	pr := &policy.AttackProbe{Schema: policy.AttackProbeSchema, Kind: "attack_probe_linear", FeatureNames: policy.AttackFeatureNames,
		Features: []int{1, 2}, Mean: []float64{0, 0}, SD: []float64{1, 1}, Coef: []float64{1, 0.5}}
	pr.Seal()
	rk := &AttackRank{Mode: policy.RankProbe, Probe: pr}
	if err := rk.Check(); err != nil {
		t.Fatal(err)
	}
	r := Benchmark(context.Background(), l, l, 3, 2, 4, cfg, BenchOptions{AttackRankB: rk})
	if r.RankB == nil || r.RankB.Changed == 0 || r.RankB.HoldViolations != 0 || r.RankB.MissingP != 0 || r.RankA != nil {
		t.Fatalf("probe stats %+v", r.RankB)
	}
	again := Benchmark(context.Background(), l, l, 3, 2, 4, cfg, BenchOptions{AttackRankB: rk})
	if !reflect.DeepEqual(r, again) {
		t.Fatal("re-ranked benchmark not repeatable")
	}
	if (&AttackRank{Mode: "best"}).Check() == nil || (&AttackRank{Mode: policy.RankProbe}).Check() == nil {
		t.Fatal("bad rank spec accepted")
	}
	t.Logf("probe re-rank: %+v; side B attacks %.2f vs A %.2f per seat-game", *r.RankB, r.SideB.Attacks, r.SideA.Attacks)
}
