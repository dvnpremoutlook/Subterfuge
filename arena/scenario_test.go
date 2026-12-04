package arena

import (
	"context"
	"testing"

	"tidebound/diplomat"
	"tidebound/learner"
)

func testPool(t *testing.T) *ScenarioPool {
	t.Helper()
	p, err := BuildScenarioPool(context.Background(), FreshLineup(), cvCfg(), 4, 11, 4)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A pool is deterministic, verified by replay, and within its thirds.
func TestScenarioPool(t *testing.T) {
	p, q := testPool(t), testPool(t)
	if p.Rejected != 0 {
		t.Fatalf("%d scenarios failed their replay check", p.Rejected)
	}
	if len(p.Scenarios) != len(q.Scenarios) {
		t.Fatalf("pool not deterministic: %d vs %d scenarios", len(p.Scenarios), len(q.Scenarios))
	}
	for i, s := range p.Scenarios {
		if s != q.Scenarios[i] {
			t.Fatalf("pool not deterministic at %d: %+v vs %+v", i, s, q.Scenarios[i])
		}
		lo, hi := 0.1+0.8*float64(s.Third)/3, 0.1+0.8*float64(s.Third+1)/3
		if s.Frac < lo-1e-9 || s.Frac >= hi+1e-9 {
			t.Fatalf("scenario %+v outside its third", s)
		}
	}
	got := 0
	for th := 0; th < 3; th++ {
		if p.Quota[th] != 4 || p.Realised[th]+p.NoCandidate[th] != 4 {
			t.Fatalf("third %d: quota %d, realised %d, no candidate %d", th, p.Quota[th], p.Realised[th], p.NoCandidate[th])
		}
		got += p.Realised[th]
	}
	if got != len(p.Scenarios) {
		t.Fatalf("realised %d, kept %d", got, len(p.Scenarios))
	}
	// restore reproduces the position, and a wrong hash is refused
	sc := p.Scenarios[len(p.Scenarios)/2]
	g, _, err := p.RestoreScenario(sc)
	if err != nil || g.T != sc.Hour || g.StateHash() != sc.Hash {
		t.Fatalf("restore: %v", err)
	}
	bad := sc
	bad.Hash = "x"
	if _, _, err := p.RestoreScenario(bad); err == nil {
		t.Fatal("a stale hash was accepted")
	}
}

// A scenario game records only the training networks' decisions after the
// restart, ends normally, and repeats exactly given its seed.
func TestScenarioGame(t *testing.T) {
	p := testPool(t)
	sp := &SelfPlay{Scenarios: p, Cfg: cvCfg()}
	sp.defaults()
	cur := freshAll()
	kinds := make([]int, Agents)
	sc := p.Scenarios[0]
	// before the hand-over nothing records
	_, bots, err := p.RestoreScenario(sc)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bots {
		pol := TacticsOf(b.(*diplomat.Agent))
		if s := pol.Learner.(*learner.Sampler); !s.NoRecord || len(s.Steps) != 0 {
			t.Fatal("the source networks record decisions")
		}
	}
	a, err := sp.playScenario(kinds, cur, nil, nil, 99, sc)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := sp.playScenario(kinds, cur, nil, nil, 99, sc)
	if a.g.Result == nil || a.g.StateHash() != b.g.StateHash() {
		t.Fatal("scenario game didn't end, or didn't repeat")
	}
	if a.scenario != sc.Hour || a.g.Result.Hours <= sc.Hour {
		t.Fatalf("restart %.1f, ended %.1f", a.scenario, a.g.Result.Hours)
	}
	if lg := LearnGames(a.g, a.seats); len(lg) == 0 {
		t.Fatal("no decisions recorded after the restart")
	}
	c, _ := sp.playScenario(kinds, cur, nil, nil, 100, sc)
	if c.g.StateHash() == a.g.StateHash() {
		t.Fatal("a different seed didn't change the continuation")
	}
	// opponents (not current) record nothing
	opp := make([]int, Agents)
	for i := range opp {
		opp[i] = seatFixed
	}
	sp.fixed = []nets{freshAll()}
	o, _ := sp.playScenario(opp, cur, nil, nil, 99, sc)
	if lg := LearnGames(o.g, o.seats); len(lg) != 0 {
		t.Fatal("opponent seats recorded decisions")
	}
}

// A training run with scenarios plays them, learns, and counts them.
func TestScenarioTraining(t *testing.T) {
	p := testPool(t)
	brains := NewAgentBrains(learner.Config{})
	st := &TrainStats{}
	sp := &SelfPlay{Games: 8, Batch: 4, Parallel: 4, EvalEvery: -1, Scenarios: p, ScenarioShare: 1, Stats: st, Cfg: cvCfg(), Seed: 3}
	v0 := brains["agent-1"].Tactics.Snapshot().Version
	if err := sp.Run(context.Background(), brains); err != nil {
		t.Fatal(err)
	}
	if st.Games != 8 || st.ScenarioGames != 8 || st.ScenarioFailed != 0 || st.Updates != 2 {
		t.Fatalf("stats %+v", st)
	}
	if st.PrefixHours <= 0 || st.SimHours <= 0 || st.TacticsSteps == 0 {
		t.Fatalf("stats %+v", st)
	}
	if brains["agent-1"].Tactics.Snapshot().Version == v0 {
		t.Fatal("no update")
	}
}

// With share 0 (the control arm), a pool and stats change nothing: the run
// trains exactly as production does. One batch, since later batches are
// played while the previous one is learned from (not bit-reproducible).
func TestScenarioControlUnchanged(t *testing.T) {
	p := testPool(t)
	run := func(sp *SelfPlay) string {
		brains := NewAgentBrains(learner.Config{})
		sp.Games, sp.Batch, sp.Parallel, sp.EvalEvery, sp.Cfg, sp.Seed = 4, 4, 4, -1, cvCfg(), 5
		if err := sp.Run(context.Background(), brains); err != nil {
			t.Fatal(err)
		}
		return LineupFrom(brains).Hash()
	}
	plain := run(&SelfPlay{})
	if run(&SelfPlay{}) != plain {
		t.Fatal("one batch of training isn't deterministic")
	}
	st := &TrainStats{}
	if got := run(&SelfPlay{Scenarios: p, Stats: st}); got != plain {
		t.Fatal("a pool at share 0, or stats, changed training")
	}
	if st.Games != 4 || st.ScenarioGames != 0 || st.Updates != 1 {
		t.Fatalf("stats %+v", st)
	}
	if run(&SelfPlay{Scenarios: p, ScenarioShare: 0.9}) == plain {
		t.Fatal("scenarios changed nothing")
	}
}
