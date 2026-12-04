package policy

import (
	"math"
	"math/rand"
	"sort"
	"testing"
)

// opts: attacks with the given travel (feature 2) and feature 1 values, then hold.
func rankOpts(travel, f1 []float64) [][]float64 {
	var o [][]float64
	for i := range travel {
		x := make([]float64, len(AttackFeatureNames))
		x[0], x[1], x[2] = 1, f1[i], travel[i]
		o = append(o, x)
	}
	h := make([]float64, len(AttackFeatureNames))
	h[0], h[FeatNoop] = 1, 1
	return append(o, h)
}

func testProbe() *AttackProbe {
	p := &AttackProbe{Schema: AttackProbeSchema, Kind: "attack_probe_linear", FeatureNames: AttackFeatureNames,
		Features: []int{1}, Mean: []float64{0}, SD: []float64{1}, Coef: []float64{1}}
	p.Seal()
	return p
}

func greedy(p []float64) int {
	i := 0
	for j := range p {
		if p[j] > p[i] {
			i = j
		}
	}
	return i
}

// Hold .40 and attacks .25/.20/.15: greedy holds, and stays holding however
// strongly the probe prefers one attack.
func TestRankGreedyHoldGate(t *testing.T) {
	opts := rankOpts([]float64{1, 1, 1}, []float64{0, 0, 9})
	p := []float64{0.25, 0.20, 0.15, 0.40}
	r := &AttackRanker{Mode: RankProbe, Probe: testProbe(), P: p}
	if got := r.Rerank(opts, greedy(p), 0); got != 3 {
		t.Fatalf("hold replaced by %d", got)
	}
	if r.Stats.HoldKept != 1 || r.Stats.Changed != 0 {
		t.Fatalf("%+v", r.Stats)
	}
}

// A greedy baseline attack becomes the probe's top attack; ties keep the
// network's order.
func TestRankGreedyAttack(t *testing.T) {
	opts := rankOpts([]float64{1, 1, 1}, []float64{0, 5, 9})
	p := []float64{0.45, 0.20, 0.15, 0.20}
	r := &AttackRanker{Mode: RankProbe, Probe: testProbe(), P: p}
	if got := r.Rerank(opts, greedy(p), 1); got != 2 {
		t.Fatalf("launched %d, want the probe's top 2", got)
	}
	if r.Stats.Changed != 1 || r.Stats.ChangedLater != 1 || r.Stats.TopAgree != 0 || r.Stats.Displacement != 2 {
		t.Fatalf("%+v", r.Stats)
	}
	// equal probe scores: the network's top
	tie := rankOpts([]float64{1, 1, 1}, []float64{3, 3, 3})
	p2 := []float64{0.1, 0.5, 0.1, 0.3}
	if got := (&AttackRanker{Mode: RankProbe, Probe: testProbe(), P: p2}).Rerank(tie, 1, 0); got != 1 {
		t.Fatalf("tie went to %d", got)
	}
	// travel: the shortest
	tr := rankOpts([]float64{2, 0.5, 1}, []float64{0, 0, 0})
	if got := (&AttackRanker{Mode: RankTravel, P: p}).Rerank(tr, 0, 0); got != 1 {
		t.Fatalf("travel picked %d", got)
	}
}

// Sampling: the re-ranked distribution keeps every hold probability, the
// attack mass and the multiset of attack probabilities (a permutation), and
// the network's own order changes nothing.
func TestRankPermutation(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 200; trial++ {
		n := 1 + rng.Intn(6)
		travel, f1 := make([]float64, n), make([]float64, n)
		for i := range f1 {
			travel[i], f1[i] = rng.Float64(), float64(rng.Intn(3)) // ties
		}
		opts := rankOpts(travel, f1)
		p := make([]float64, n+1)
		z := 0.0
		for i := range p {
			p[i] = rng.ExpFloat64()
			if rng.Intn(5) == 0 && i < n {
				p[i] = p[(i+1)%n] // equal probabilities
			}
			z += p[i]
		}
		for i := range p {
			p[i] /= z
		}
		for _, mode := range RankModes {
			r := &AttackRanker{Mode: mode, Probe: testProbe(), P: p}
			q := make([]float64, n+1)
			for b := range p {
				q[r.Rerank(opts, b, 0)] += p[b]
			}
			if math.Abs(q[n]-p[n]) > 1e-12 {
				t.Fatalf("%s: hold %v → %v", mode, p[n], q[n])
			}
			a, c := append([]float64(nil), p[:n]...), append([]float64(nil), q[:n]...)
			sort.Float64s(a)
			sort.Float64s(c)
			for i := range a {
				if math.Abs(a[i]-c[i]) > 1e-12 {
					t.Fatalf("%s: attack probabilities %v → %v", mode, p[:n], q[:n])
				}
			}
			if mode == RankPolicy {
				for b := range p {
					if got := (&AttackRanker{Mode: mode, P: p}).Rerank(opts, b, 0); got != b {
						t.Fatalf("policy order moved %d to %d (p %v)", b, got, p)
					}
				}
			}
			if r.Stats.HoldViolations != 0 {
				t.Fatal("hold violated")
			}
		}
	}
}

// Edge cases: no attacks, one attack, NaN scores, missing probabilities,
// tampered or foreign artifacts.
func TestRankEdges(t *testing.T) {
	hold := rankOpts(nil, nil)
	r := &AttackRanker{Mode: RankProbe, Probe: testProbe()}
	if r.Rerank(hold, 0, 0) != 0 || r.Stats.Decisions != 0 {
		t.Fatal("hold-only decision touched")
	}
	one := rankOpts([]float64{1}, []float64{1})
	if r.Rerank(one, 0, 0) != 0 || r.Stats.Eligible != 0 || r.Stats.Attacks != 1 {
		t.Fatalf("single attack: %+v", r.Stats)
	}
	nan := rankOpts([]float64{1, 1}, []float64{math.NaN(), 1})
	r.P = []float64{0.6, 0.3, 0.1}
	if got := r.Rerank(nan, 0, 0); got != 1 || r.Stats.Invalid != 1 {
		t.Fatalf("NaN: %d %+v", got, r.Stats)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("missing probabilities passed")
			}
		}()
		(&AttackRanker{Mode: RankProbe, Probe: testProbe()}).Rerank(nan, 0, 0)
	}()
	p := testProbe()
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	p.Coef[0] = 2
	if p.Check() == nil {
		t.Fatal("edited probe passed")
	}
	q := testProbe()
	q.FeatureNames = AttackFeatureNamesV2
	q.Seal()
	if q.Check() == nil {
		t.Fatal("probe on other features passed")
	}
}
