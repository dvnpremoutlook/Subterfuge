package learner

import (
	"encoding/json"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"tidebound/policy"
)

// criticBatch is a batch of rig-head decisions whose seats win when an extra
// critic feature (one the existing value heads don't read) is set.
func criticBatch(net *Net, rng *rand.Rand, seats int) []Game {
	extra := len(policy.StateNames) // e_inflight_crew/50
	var out []Seat
	for s := 0; s < seats; s++ {
		st := make([]float64, len(policy.CriticNames))
		for j := range st {
			st[j] = rng.Float64() * 0.1
		}
		r := 0.0
		if s%2 == 0 {
			st[extra], r = 1, 1
		}
		n := policy.FeatureCount(policy.HeadRig)
		opts := [][]float64{make([]float64, n), make([]float64, n), make([]float64, n)}
		for _, o := range opts {
			for j := range o {
				o[j] = rng.Float64()
			}
		}
		sm := &Sampler{Net: net, Rng: rng}
		sm.PickState(policy.HeadRig, opts, st)
		sm.PickState(policy.HeadRig, opts, policy.WithPick(st, 1))
		out = append(out, Seat{Steps: sm.Steps, Reward: r})
	}
	return []Game{{Seats: out}}
}

// A fresh residual adds exactly 0: the first update with it changes the
// policy and the existing critic exactly as without it, and only the
// residual's readouts move.
func TestResidualStartsAsControl(t *testing.T) {
	for _, epochs := range []int{1, 3} {
		cfg := Config{Epochs: epochs, ClipNorm: 1e9} // no norm clip: epochs 2+ see the same advantages, not the same norm
		if epochs == 1 {
			cfg.ClipNorm = 0 // production clip
		}
		base := NewTrainer(TacticsSpec(), nil, cfg)
		res := NewTrainer(TacticsSpec(), nil, cfg)
		res.SetResidual(true)
		games := criticBatch(base.Snapshot(), rand.New(rand.NewSource(3)), 8)
		for _, g := range games {
			for _, s := range g.Seats {
				for _, st := range s.Steps {
					if v := res.Snapshot().Res.Estimate(res.Spec, st); v != 0 {
						t.Fatalf("fresh residual estimates %v", v)
					}
				}
			}
		}
		mb, nb := base.Learn(games)
		mr, nr := res.Learn(games)
		if !reflect.DeepEqual(nb.Heads, nr.Heads) {
			t.Fatalf("epochs %d: the residual changed the policy update", epochs)
		}
		if epochs == 1 && !reflect.DeepEqual(nb.Values, nr.Values) {
			t.Fatal("the residual changed the existing critic's first update")
		}
		if mb.ExplainedVar != mr.ExplainedVar || mb.AdvStd != mr.AdvStd || mb.KL != mr.KL || mb.GradNorm != mr.GradNorm {
			t.Fatalf("metrics differ: %+v vs %+v", mb, mr)
		}
		if mr.ExplainedVarBase != mr.ExplainedVar || mr.ResGradNorm == 0 || mb.ResGradNorm != 0 {
			t.Fatalf("residual telemetry: %+v", mr)
		}
		fresh := NewResidual(res.Spec)
		if reflect.DeepEqual(fresh.Out, nr.Res.Out) || !reflect.DeepEqual(fresh.W, nr.Res.W) && epochs == 1 {
			// one epoch from zero readouts: only the readouts get a gradient
			t.Fatal("the residual's readouts didn't learn, or its hidden layer moved in its first step")
		}
	}
}

// The residual's gradient matches finite differences.
func TestResidualGradient(t *testing.T) {
	spec := TacticsSpec()
	r := NewResidual(spec)
	rng := rand.New(rand.NewSource(5))
	for h := range r.Out {
		for i := range r.Out[h] {
			r.Out[h][i] = rng.NormFloat64()
		}
	}
	st := Step{Head: int(policy.HeadHire), Options: [][]float64{{1}, {2}, {3}}, State: make([]float64, len(policy.CriticNames))}
	for j := range st.State {
		st.State[j] = rng.Float64()
	}
	x := residualInput(st, spec)
	g := zeroRes(r)
	_, hid := r.forward(st.Head, x)
	g.add(r, st.Head, x, hid, 1)
	check := func(name string, p *float64, want float64) {
		const e = 1e-6
		old := *p
		*p = old + e
		up := r.Estimate(spec, st)
		*p = old - e
		dn := r.Estimate(spec, st)
		*p = old
		if got := (up - dn) / (2 * e); math.Abs(got-want) > 1e-6 {
			t.Errorf("%s: numeric %.7f analytic %.7f", name, got, want)
		}
	}
	h := st.Head
	check("w[3][2]", &r.W[3][2], g.w[3][2])
	check("w[10][len-1]", &r.W[10][r.In-1], g.w[10][r.In-1])
	check("b[7]", &r.B[7], g.b[7])
	check("out[h][5]", &r.Out[h][5], g.out[h][5])
	check("outB[h]", &r.OutB[h], g.outB[h])
	if g.outB[0] != 0 && h != 0 {
		t.Error("another head's readout got a gradient")
	}
}

// The residual learns what the existing critic can't see (a feature only it
// reads), so the combined estimate explains more than the existing part.
func TestResidualLearns(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{})
	tr.SetResidual(true)
	rng := rand.New(rand.NewSource(7))
	var first, last Metrics
	for b := 0; b < 200; b++ {
		m, _ := tr.Learn(criticBatch(tr.Snapshot(), rng, 8))
		if b == 0 {
			first = m
		}
		last = m
		if math.IsNaN(m.ValueLoss) || math.IsNaN(m.ResGradNorm) {
			t.Fatal("non-finite training signal")
		}
	}
	if last.ValueLoss >= first.ValueLoss || last.ExplainedVar < 0.5 || last.ExplainedVar <= last.ExplainedVarBase {
		t.Fatalf("residual didn't learn: loss %.3f → %.3f, explained %.2f (existing alone %.2f)", first.ValueLoss,
			last.ValueLoss, last.ExplainedVar, last.ExplainedVarBase)
	}
	if err := tr.Snapshot().Validate(tr.Spec); err != nil {
		t.Fatal(err)
	}
}

// A decision's residual input doesn't depend on the option chosen, and
// extra recorded critic features change nothing the existing critic learns.
func TestCriticInputs(t *testing.T) {
	spec := TacticsSpec()
	st := Step{Head: 1, Options: [][]float64{{1, 2}, {3, 4}}, Chosen: 0, P: 0.4, State: make([]float64, len(policy.CriticNames))}
	for j := range st.State {
		st.State[j] = float64(j) / 10
	}
	other := st
	other.Chosen, other.P = 1, 0.6
	if !reflect.DeepEqual(residualInput(st, spec), residualInput(other, spec)) {
		t.Fatal("the residual input depends on the choice")
	}
	if got := len(residualInput(st, spec)); got != len(policy.CriticNames)+int(policy.NumHeads)+1 {
		t.Fatalf("input width %d", got)
	}
	// baseline: the same batch with only StateNames recorded trains identically
	games := criticBatch(New(spec, 1), rand.New(rand.NewSource(9)), 6)
	short := make([]Game, len(games))
	for i, g := range games {
		short[i] = Game{Rewards: g.Rewards}
		for _, s := range g.Seats {
			var steps []Step
			for _, x := range s.Steps {
				x.State = x.State[:len(policy.StateNames)]
				steps = append(steps, x)
			}
			short[i].Seats = append(short[i].Seats, Seat{Steps: steps, Reward: s.Reward})
		}
	}
	_, a := NewTrainer(spec, nil, Config{}).Learn(games)
	_, b := NewTrainer(spec, nil, Config{}).Learn(short)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("recording the extra critic features changed baseline training")
	}
}

// Checkpoints: a network without a residual serialises exactly as before; one
// with it round-trips and validates; removing it restores the control.
func TestResidualCheckpoint(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{})
	b, _ := json.Marshal(tr.Snapshot())
	if strings.Contains(string(b), `"res"`) {
		t.Fatal("a control network carries a residual field")
	}
	before := tr.Snapshot()
	tr.SetResidual(true)
	tr.Learn(criticBatch(tr.Snapshot(), rand.New(rand.NewSource(1)), 4))
	n := tr.Snapshot()
	if n.Res == nil || n.Validate(tr.Spec) != nil || !n.Compatible(tr.Spec) {
		t.Fatal("residual network doesn't validate")
	}
	var back Net
	raw, _ := json.Marshal(n)
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back.Res, n.Res) || !reflect.DeepEqual(back.Heads, n.Heads) {
		t.Fatal("residual didn't round-trip")
	}
	bad := n.Clone()
	bad.Res.OutB = bad.Res.OutB[:1]
	if bad.Validate(tr.Spec) == nil {
		t.Fatal("a malformed residual validated")
	}
	// restore (rollback) brings back the stored network as it was
	tr.Restore(before)
	if tr.Snapshot().Res != nil {
		t.Fatal("restoring a control network kept a residual")
	}
	tr.Restore(n)
	if !reflect.DeepEqual(tr.Snapshot().Res, n.Res) {
		t.Fatal("restoring a residual network lost it")
	}
	tr.SetResidual(false)
	if tr.Snapshot().Res != nil {
		t.Fatal("SetResidual(false) kept it")
	}
}
