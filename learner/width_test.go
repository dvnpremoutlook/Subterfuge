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

// trainedNet is a tactics network whose hidden units matter (random output
// weights), so widening is tested on a nontrivial function.
func trainedNet(seed int64) *Net {
	n := New(TacticsSpec(), seed)
	rng := rand.New(rand.NewSource(seed))
	for _, hn := range n.Heads {
		for i := range hn.Out {
			hn.Out[i], hn.B[i] = rng.NormFloat64(), rng.NormFloat64()*0.3
		}
	}
	return n
}

func randOpts(rng *rand.Rand, k, in int) [][]float64 {
	var out [][]float64
	for i := 0; i < k; i++ {
		x := make([]float64, in)
		for j := range x {
			x[j] = rng.Float64()*2 - 0.5
		}
		out = append(out, x)
	}
	return out
}

// Widening changes no score, probability, choice, seeded draw or value.
func TestWidenExact(t *testing.T) {
	base := trainedNet(3)
	wide := base.Clone()
	hash, err := wide.WidenActor(64)
	if err != nil || hash == "" || wide.Width != 64 || wide.ActorWidth() != 64 {
		t.Fatalf("widen: %v %q %d", err, hash, wide.Width)
	}
	if h2, _ := base.Clone().WidenActor(64); h2 != hash {
		t.Fatal("widening isn't deterministic")
	}
	if !reflect.DeepEqual(base.Values, wide.Values) || wide.Res != nil {
		t.Fatal("widening touched the critic")
	}
	rng := rand.New(rand.NewSource(9))
	for h, hn := range base.Heads {
		if len(wide.Heads[h].W) != 64 || len(wide.Values[h].W) != Hidden {
			t.Fatalf("head %d: widths %d / %d", h, len(wide.Heads[h].W), len(wide.Values[h].W))
		}
		for i := Hidden; i < 64; i++ {
			if wide.Heads[h].Out[i] != 0 || wide.Heads[h].B[i] != 0 || reflect.DeepEqual(wide.Heads[h].W[i], wide.Heads[h].W[Hidden]) && i > Hidden {
				t.Fatal("new units aren't zero-output, zero-bias, distinct")
			}
		}
		for trial := 0; trial < 50; trial++ {
			opts := randOpts(rng, 2+trial%6, hn.In)
			if trial == 0 { // a tie
				opts[1] = append([]float64(nil), opts[0]...)
			}
			pa, pb := base.Probs(h, opts), wide.Probs(h, opts)
			if !reflect.DeepEqual(pa, pb) {
				t.Fatalf("head %d: probabilities differ: %v vs %v", h, pa, pb)
			}
			for _, x := range opts {
				la, ha := base.ScoreParts(h, x)
				lb, hb := wide.ScoreParts(h, x)
				if la != lb || ha != hb {
					t.Fatalf("head %d: score parts differ", h)
				}
			}
			for _, greedy := range []bool{true, false} {
				sa := &Sampler{Net: base, Rng: rand.New(rand.NewSource(int64(trial))), Greedy: greedy}
				sb := &Sampler{Net: wide, Rng: rand.New(rand.NewSource(int64(trial))), Greedy: greedy}
				for k := 0; k < 5; k++ {
					if a, b := sa.PickHead(h, opts), sb.PickHead(h, opts); a != b {
						t.Fatalf("head %d: choice %d vs %d", h, a, b)
					}
				}
				if !reflect.DeepEqual(sa.Steps, sb.Steps) {
					t.Fatal("recorded steps differ")
				}
			}
		}
	}
	if _, err := wide.WidenActor(32); err == nil {
		t.Fatal("narrowing accepted")
	}
}

// New units learn: output weights in the first step, input weights once
// those have moved; the critic stays at its width and the telemetry is
// finite.
func TestWidenLearns(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), trainedNet(5), Config{Epochs: 1})
	if _, err := tr.Widen(64); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(2))
	n0 := tr.Snapshot()
	m1, n1 := tr.Learn(criticBatch(tr.Snapshot(), rng, 8))
	h := int(policy.HeadRig)
	if reflect.DeepEqual(n0.Heads[h].Out[Hidden:], n1.Heads[h].Out[Hidden:]) {
		t.Fatal("new output weights didn't move in the first step")
	}
	if !reflect.DeepEqual(n0.Heads[h].W[Hidden:], n1.Heads[h].W[Hidden:]) {
		t.Fatal("new input weights moved before their output weights were nonzero")
	}
	_, n2 := tr.Learn(criticBatch(tr.Snapshot(), rng, 8))
	if reflect.DeepEqual(n1.Heads[h].W[Hidden:], n2.Heads[h].W[Hidden:]) {
		t.Fatal("new input weights didn't move in the second step")
	}
	c := m1.Capacity
	if c == nil || c.NewUpdate <= 0 || c.OldUpdate <= 0 || c.NewOutNorm <= 0 || c.NewInUpdate != 0 || c.NewActVar <= 0 {
		t.Fatalf("capacity telemetry %+v", c)
	}
	for _, v := range []float64{c.OldRMS, c.NewRMS, c.Corr, c.AblationKL, c.NewSat} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("non-finite telemetry %+v", c)
		}
	}
	if n2.Validate(tr.Spec) != nil || len(n2.Values[h].W) != Hidden {
		t.Fatal("widened network invalid, or the critic was widened")
	}
	// a production-width network has no capacity telemetry
	if m, _ := NewTrainer(TacticsSpec(), nil, Config{}).Learn(criticBatch(New(TacticsSpec(), 1), rng, 4)); m.Capacity != nil {
		t.Fatal("telemetry at width 32")
	}
}

// The gradient of a widened head (new units included) matches finite
// differences.
func TestWidenGradient(t *testing.T) {
	n := trainedNet(4)
	n.WidenActor(64)
	h := int(policy.HeadRig)
	hn := n.Heads[h]
	for i := Hidden; i < 64; i++ {
		hn.Out[i] = 0.5 * float64(i%5-2)
	}
	opts := randOpts(rand.New(rand.NewSource(8)), 4, hn.In)
	chosen := 1
	logp := func() float64 { p, _ := hn.probs(opts); return math.Log(p[chosen]) }
	g := zeroLike(n)
	p, hid := hn.probs(opts)
	for j, x := range opts {
		c := -p[j]
		if j == chosen {
			c++
		}
		g[h].add(hn, x, hid[j], c)
	}
	check := func(name string, ptr *float64, want float64) {
		const e = 1e-6
		old := *ptr
		*ptr = old + e
		up := logp()
		*ptr = old - e
		dn := logp()
		*ptr = old
		if got := (up - dn) / (2 * e); math.Abs(got-want) > 1e-5 {
			t.Errorf("%s: numeric %.6f analytic %.6f", name, got, want)
		}
	}
	check("w[40][3]", &hn.W[40][3], g[h].w[40][3])
	check("b[50]", &hn.B[50], g[h].b[50])
	check("out[63]", &hn.Out[63], g[h].out[63])
	check("w[5][2]", &hn.W[5][2], g[h].w[5][2])
}

// Checkpoints record the width; a malformed width is rejected rather than
// silently reset; restoring a production network brings width 32 back.
func TestWidenCheckpoint(t *testing.T) {
	spec := TacticsSpec()
	base := New(spec, 1)
	b, _ := json.Marshal(base)
	if strings.Contains(string(b), `"width"`) {
		t.Fatal("a production network records a width")
	}
	wide := base.Clone()
	wide.WidenActor(64)
	raw, _ := json.Marshal(wide)
	var back Net
	if err := json.Unmarshal(raw, &back); err != nil || back.Width != 64 || back.Validate(spec) != nil || !back.Compatible(spec) {
		t.Fatal("widened network didn't round-trip")
	}
	bad := wide.Clone()
	bad.Heads[2].W = bad.Heads[2].W[:Hidden]
	if bad.Validate(spec) == nil || bad.Compatible(spec) {
		t.Fatal("a head of the wrong width was accepted")
	}
	bad = wide.Clone()
	bad.Width = 0
	if bad.Compatible(spec) {
		t.Fatal("64 units without a width were accepted")
	}
	// a trainer keeps a widened network as is (no reset to a fresh one)
	tr := NewTrainer(spec, wide, Config{})
	if tr.Snapshot().Width != 64 || !reflect.DeepEqual(tr.Snapshot().Heads, wide.Heads) {
		t.Fatal("trainer reset a widened network")
	}
	tr.Restore(base)
	if tr.Snapshot().ActorWidth() != Hidden {
		t.Fatal("restoring a production network kept the width")
	}
	// upgrading an earlier revision keeps the width
	if up, ok := spec.Upgrade(wide, 1); ok && up.Width != 64 {
		t.Fatal("upgrade dropped the width")
	}
}
