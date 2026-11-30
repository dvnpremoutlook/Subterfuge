package learner

import (
	"math"
	"math/rand"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
	"tidebound/policy"
)

// option builds an attack-head feature vector with the given set features.
func option(set map[string]float64) []float64 {
	f := make([]float64, policy.NumFeatures)
	for j, n := range policy.FeatureNames {
		f[j] = set[n]
	}
	f[0] = 1
	return f
}

func TestFreshNetFollowsHeuristic(t *testing.T) {
	n := New(TacticsSpec(), 1)
	opts := [][]float64{option(map[string]float64{"heuristic": 1}), option(nil), option(nil), option(map[string]float64{"noop": 1})}
	p, _ := n.Heads[policy.HeadAttack].probs(opts)
	if p[0] < 0.75 {
		t.Fatalf("heuristic option has p=%.2f, want most of the mass", p[0])
	}
}

// TestGradient checks the analytic gradient of log p(chosen) against finite differences.
func TestGradient(t *testing.T) {
	n := New(TacticsSpec(), 3)
	rng := rand.New(rand.NewSource(4))
	hn := n.Heads[policy.HeadRig]
	for i := range hn.Out {
		hn.Out[i] = rng.NormFloat64()
	}
	var opts [][]float64
	for k := 0; k < 4; k++ {
		x := make([]float64, hn.In)
		for j := range x {
			x[j] = rng.Float64()
		}
		opts = append(opts, x)
	}
	chosen := 2
	logp := func() float64 {
		p, _ := hn.probs(opts)
		return math.Log(p[chosen])
	}
	g := zeroLike(n)
	p, hid := hn.probs(opts)
	for j, x := range opts {
		c := -p[j]
		if j == chosen {
			c++
		}
		g[policy.HeadRig].add(hn, x, hid[j], c)
	}
	check := func(name string, ptr *float64, want float64) {
		const h = 1e-6
		old := *ptr
		*ptr = old + h
		up := logp()
		*ptr = old - h
		dn := logp()
		*ptr = old
		if got := (up - dn) / (2 * h); math.Abs(got-want) > 1e-5 {
			t.Errorf("%s: numeric %.6f analytic %.6f", name, got, want)
		}
	}
	check("lin[3]", &hn.Lin[3], g[policy.HeadRig].lin[3])
	check("w[5][2]", &hn.W[5][2], g[policy.HeadRig].w[5][2])
	check("b[7]", &hn.B[7], g[policy.HeadRig].b[7])
	check("out[1]", &hn.Out[1], g[policy.HeadRig].out[1])
}

// TestLearnsRewardedChoice: seats that pick option 1 win; the network should
// learn to prefer it.
func TestLearnsRewardedChoice(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{LR: 0.02})
	rng := rand.New(rand.NewSource(5))
	opts := [][]float64{option(map[string]float64{"heuristic": 1}), option(map[string]float64{"rig": 1}),
		option(map[string]float64{"noop": 1})}
	share := func() float64 {
		p := tr.Snapshot().Probs(int(policy.HeadAttack), opts)
		return p[1]
	}
	before := share()
	for batch := 0; batch < 100; batch++ {
		net := tr.Snapshot()
		var games []Game
		for game := 0; game < 3; game++ {
			var seats []Seat
			for s := 0; s < 6; s++ {
				sm := &Sampler{Net: net, Rng: rng}
				hits := 0
				for k := 0; k < 5; k++ {
					if sm.Pick(policy.HeadAttack, opts) == 1 {
						hits++
					}
				}
				seats = append(seats, Seat{Steps: sm.Steps, Reward: float64(hits)/5 + 0.1*rng.Float64()})
			}
			games = append(games, Game{Seats: seats})
		}
		if m, _ := tr.Learn(games); m.KL > 0.5 {
			t.Fatalf("one update moved the policy too far: KL %.3f", m.KL)
		}
	}
	if after := share(); after < before+0.3 {
		t.Fatalf("rewarded option share %.2f -> %.2f, want a clear rise", before, after)
	}
}

func TestPolicyPlaysWithLearner(t *testing.T) {
	net := New(TacticsSpec(), 1)
	var samplers []*Sampler
	var seats []engine.Bot
	for i := 0; i < 4; i++ {
		s := &Sampler{Net: net, Rng: rand.New(rand.NewSource(int64(i)))}
		p := policy.New(policy.DefaultGenome())
		p.Learner = s
		samplers = append(samplers, s)
		seats = append(seats, p)
	}
	seats = append(seats, bots.Factories["greedy"]())
	g := engine.New(seats, 7, engine.DefaultConfig(), nil)
	g.Run()
	heads := map[policy.Head]int{}
	for _, s := range samplers {
		for _, st := range s.Steps {
			heads[policy.Head(st.Head)]++
			if want := policy.FeatureCount(policy.Head(st.Head)); len(st.Options[0]) != want {
				t.Fatalf("head %d: %d features, want %d", st.Head, len(st.Options[0]), want)
			}
		}
	}
	for h := policy.Head(0); h < policy.NumHeads; h++ {
		if heads[h] == 0 {
			t.Errorf("no %s decisions recorded", policy.HeadNames[h])
		}
	}
	tr := NewTrainer(TacticsSpec(), net, Config{})
	var ss []Seat
	for i, s := range samplers {
		ss = append(ss, Seat{Steps: s.Steps, Reward: policy.Score(g.Result, i, g.Cfg.VictoryOre)})
	}
	m, _ := tr.Learn([]Game{{Seats: ss}})
	if m.Version != 1 || m.Seats != 4 {
		t.Fatalf("metrics %+v", m)
	}
	t.Logf("steps %v heuristic %v entropy %v", m.Steps, m.Heuristic, m.Entropy)
}

// TestValueLearns: seats whose decisions show "rig" > 0 finish well; the
// value head of that decision should learn to expect it.
func TestValueLearns(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{LR: 0.02})
	rng := rand.New(rand.NewSource(8))
	good := [][]float64{option(map[string]float64{"rig": 1, "heuristic": 1}), option(map[string]float64{"rig": 1, "noop": 1})}
	bad := [][]float64{option(map[string]float64{"heuristic": 1}), option(map[string]float64{"noop": 1})}
	var first, last float64
	for batch := 0; batch < 120; batch++ {
		net := tr.Snapshot()
		var seats []Seat
		for s := 0; s < 8; s++ {
			opts, r := bad, 0.0
			if s%2 == 0 {
				opts, r = good, 1.0
			}
			sm := &Sampler{Net: net, Rng: rng}
			sm.Pick(policy.HeadAttack, opts)
			seats = append(seats, Seat{Steps: sm.Steps, Reward: r})
		}
		m, _ := tr.Learn([]Game{{Seats: seats}})
		if batch == 0 {
			first = m.ValueLoss
		}
		last = m.ValueLoss
	}
	net := tr.Snapshot()
	vGood, _ := net.Values[policy.HeadAttack].forward(meanOption(good))
	vBad, _ := net.Values[policy.HeadAttack].forward(meanOption(bad))
	if last > first/3 || vGood < 0.5 || vBad > -0.5 {
		t.Fatalf("value loss %.3f -> %.3f; V(good) %.2f, V(bad) %.2f", first, last, vGood, vBad)
	}
}

// TestNoDriftToUniform: with rewards that are pure noise (as most single
// decisions look), the exploration bonus must not push a confident head to
// choosing at random (what happened with a constant bonus).
func TestNoDriftToUniform(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{})
	rng := rand.New(rand.NewSource(12))
	opts := [][]float64{option(map[string]float64{"heuristic": 1}), option(map[string]float64{"rig": 1}),
		option(map[string]float64{"dormant": 1}), option(map[string]float64{"noop": 1})}
	for batch := 0; batch < 300; batch++ {
		net := tr.Snapshot()
		var games []Game
		for g := 0; g < 4; g++ {
			var seats []Seat
			for s := 0; s < 10; s++ {
				sm := &Sampler{Net: net, Rng: rng}
				for k := 0; k < 20; k++ {
					sm.Pick(policy.HeadAttack, opts)
				}
				seats = append(seats, Seat{Steps: sm.Steps, Reward: rng.Float64()})
			}
			games = append(games, Game{Seats: seats})
		}
		tr.Learn(games)
	}
	p := tr.Snapshot().Probs(int(policy.HeadAttack), opts)
	if p[0] < 0.5 {
		t.Fatalf("noise drifted the head away from its hint: p(hint) = %.2f (%v)", p[0], p)
	}
}

// TestRevisionStartsOver: a stored network made for another revision of the
// spec's inputs is not reused; the trainer starts fresh and keeps counting versions.
func TestRevisionStartsOver(t *testing.T) {
	old := New(TacticsSpec(), 1)
	old.Version = 40
	spec := TacticsSpec()
	spec.Rev = 1
	if old.Compatible(spec) {
		t.Fatal("a network of revision 0 should not fit revision 1")
	}
	n := NewTrainer(spec, old, Config{}).Snapshot()
	if n.Rev != 1 || n.Version != 40 || !n.Compatible(spec) {
		t.Fatalf("got rev %d version %d", n.Rev, n.Version)
	}
}
