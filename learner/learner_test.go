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
	spec.Rev, spec.From = 9, nil
	if old.Compatible(spec) {
		t.Fatal("a network of another revision should not fit")
	}
	n := NewTrainer(spec, old, Config{}).Snapshot()
	if n.Rev != 9 || n.Version != 40 || !n.Compatible(spec) {
		t.Fatalf("got rev %d version %d", n.Rev, n.Version)
	}
}

// TestMigrateTacticsV0: a trained revision-0 tactics network keeps its
// weights: attack and rig score every option exactly as before, the hire
// head as before on the old features, and the new escort head follows its hint.
func TestMigrateTacticsV0(t *testing.T) {
	spec := TacticsSpec().ForAgent("agent-2")
	v0 := spec.From[len(spec.From)-1] // revision 0
	old := New(v0, 3)
	rng := rand.New(rand.NewSource(9))
	for _, hn := range old.all() { // pretend it was trained
		for i := range hn.Out {
			hn.Out[i], hn.B[i] = rng.NormFloat64(), rng.NormFloat64()
		}
		for j := range hn.Lin {
			hn.Lin[j] = rng.NormFloat64()
		}
	}
	old.Version, old.Games = 625, 66191
	if !spec.CanUpgrade(old) || old.Compatible(spec) {
		t.Fatal("revision-0 network should be upgradable, not compatible")
	}
	tr := NewTrainer(spec, old, Config{})
	n := tr.Snapshot()
	if n.Version != 625 || n.Games != 66191 || n.Rev != spec.Rev || !n.Compatible(spec) {
		t.Fatalf("migrated net v%d games %d rev %d", n.Version, n.Games, n.Rev)
	}
	opts := func(nf int) [][]float64 {
		var out [][]float64
		for k := 0; k < 4; k++ {
			x := make([]float64, nf)
			for j := range x {
				x[j] = rng.Float64()
			}
			out = append(out, x)
		}
		return out
	}
	// every old head: old features in the same place, new ones appended;
	// with the new ones set, scores still match (their weights start at zero)
	for h, oldN := range map[policy.Head]int{policy.HeadAttack: len(policy.AttackFeatureNamesV1),
		policy.HeadRig: len(policy.RigFeatureNames), policy.HeadHire: len(policy.HireFeatureNamesV0)} {
		o := opts(policy.FeatureCount(h))
		var o0 [][]float64
		for _, x := range o {
			o0 = append(o0, x[:oldN])
		}
		a, b := old.Probs(int(h), o0), n.Probs(int(h), o)
		for i := range a {
			if math.Abs(a[i]-b[i]) > 1e-12 {
				t.Fatalf("%s changed: %v vs %v", policy.HeadNames[h], a, b)
			}
		}
	}
	// escort is new and imitates its hint
	go1 := make([]float64, policy.FeatureCount(policy.HeadEscort))
	stay := make([]float64, len(go1))
	go1[0], go1[1], go1[3], stay[0], stay[2] = 1, 1, 1, 1, 1
	if p := n.Probs(int(policy.HeadEscort), [][]float64{go1, stay}); p[0] < 0.9 {
		t.Fatalf("fresh escort head should follow its hint: %v", p)
	}
}

func TestValidate(t *testing.T) {
	spec := TacticsSpec()
	if err := New(spec, 1).Validate(spec); err != nil {
		t.Fatal(err)
	}
	var nilNet *Net
	bad := map[string]func(n *Net){
		"nil value head": func(n *Net) { n.Values[1] = nil },
		"short lin":      func(n *Net) { n.Heads[2].Lin = n.Heads[2].Lin[:3] },
		"short row":      func(n *Net) { n.Values[0].W[5] = n.Values[0].W[5][:1] },
		"non-finite":     func(n *Net) { n.Heads[0].Out[3] = math.NaN() },
		"missing head":   func(n *Net) { n.Heads = n.Heads[:2] },
		"other revision": func(n *Net) { n.Rev = 7 },
	}
	for name, breakIt := range bad {
		n := New(spec, 1)
		breakIt(n)
		if n.Validate(spec) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if nilNet.Validate(spec) == nil || nilNet.Compatible(spec) || spec.CanUpgrade(nilNet) {
		t.Fatal("a nil network must be rejected")
	}
	if _, ok := spec.Upgrade(nilNet, 1); ok {
		t.Fatal("upgraded nil")
	}
}

// TestMigrateTacticsV1: a revision-1 network (with an escort head) keeps its
// escort weights; the place head is new.
func TestMigrateTacticsV1(t *testing.T) {
	spec := TacticsSpec().ForAgent("agent-5")
	var v1 Spec
	for _, f := range spec.From {
		if f.Rev == 1 {
			v1 = f
		}
	}
	old := New(v1, 4)
	old.Rev = 1
	for i := range old.Heads[3].Out {
		old.Heads[3].Out[i] = float64(i%5) - 2
	}
	if !spec.CanUpgrade(old) {
		t.Fatal("revision 1 should migrate")
	}
	n, _ := spec.Upgrade(old, 1)
	o := [][]float64{make([]float64, policy.FeatureCount(policy.HeadEscort)), make([]float64, policy.FeatureCount(policy.HeadEscort))}
	o[0][0], o[0][1], o[1][0], o[1][2] = 1, 1, 1, 1
	a, b := old.Probs(int(policy.HeadEscort), o), n.Probs(int(policy.HeadEscort), o)
	if math.Abs(a[0]-b[0]) > 1e-12 || len(n.Heads) != int(policy.NumHeads) {
		t.Fatalf("escort changed: %v vs %v", a, b)
	}
}

// TestMigrateStateV2: a revision-2 network migrates to revision 3 with its
// policy heads unchanged and its value estimates unchanged even when the
// situation inputs are set (their weights start at zero).
func TestMigrateStateV2(t *testing.T) {
	spec := TacticsSpec().ForAgent("agent-7")
	v2 := spec.From[1]
	if v2.Rev != 2 || len(v2.State) != 0 || len(spec.State) == 0 {
		t.Fatal("specs")
	}
	old := New(v2, 5)
	old.Rev = 2
	rng := rand.New(rand.NewSource(3))
	for _, hn := range old.all() {
		for i := range hn.Out {
			hn.Out[i] = rng.NormFloat64()
		}
	}
	n, ok := spec.Upgrade(old, 1)
	if !ok || n.Validate(spec) != nil {
		t.Fatal("upgrade failed")
	}
	opts := [][]float64{make([]float64, policy.FeatureCount(policy.HeadRig)), make([]float64, policy.FeatureCount(policy.HeadRig))}
	for _, o := range opts {
		for j := range o {
			o[j] = rng.Float64()
		}
	}
	state := make([]float64, len(spec.State))
	for j := range state {
		state[j] = rng.Float64()
	}
	v0, _ := old.Values[policy.HeadRig].forward(meanOption(opts))
	v1, _ := n.Values[policy.HeadRig].forward(valueInput(opts, state, len(spec.State)))
	if math.Abs(v0-v1) > 1e-12 {
		t.Fatalf("value changed: %v vs %v", v0, v1)
	}
	a, b := old.Probs(int(policy.HeadRig), opts), n.Probs(int(policy.HeadRig), opts)
	if math.Abs(a[0]-b[0]) > 1e-12 {
		t.Fatal("policy changed")
	}
}

// TestValueUsesState: the value head learns from the situation when the
// options say nothing about the outcome.
func TestValueUsesState(t *testing.T) {
	tr := NewTrainer(TacticsSpec(), nil, Config{LR: 0.02})
	rng := rand.New(rand.NewSource(11))
	opts := [][]float64{option(map[string]float64{"heuristic": 1}), option(map[string]float64{"noop": 1})}
	var first, last float64
	for batch := 0; batch < 150; batch++ {
		net := tr.Snapshot()
		var seats []Seat
		for s := 0; s < 8; s++ {
			st := make([]float64, len(policy.StateNames))
			r := 0.0
			if s%2 == 0 {
				st[0], r = 1, 1 // ahead on ore: will finish well
			}
			sm := &Sampler{Net: net, Rng: rng}
			sm.PickState(policy.HeadAttack, opts, st)
			seats = append(seats, Seat{Steps: sm.Steps, Reward: r})
		}
		m, _ := tr.Learn([]Game{{Seats: seats}})
		if batch == 0 {
			first = m.ExplainedVar
		}
		last = m.ExplainedVar
	}
	if last < 0.5 || last <= first {
		t.Fatalf("explained variance %.2f -> %.2f: the value head should learn from the situation", first, last)
	}
}

// TestMigrateReserveV3: a revision-3 network migrates to revision 4 with
// its attack choices unchanged on options without the new features (reserve
// attacks, hidden defenders), whose weights start at zero.
func TestMigrateReserveV3(t *testing.T) {
	spec := TacticsSpec().ForAgent("agent-2")
	v3 := spec.From[0]
	if v3.Rev != 3 || spec.Rev != 4 {
		t.Fatal("specs")
	}
	old := New(v3, 5)
	old.Rev = 3
	rng := rand.New(rand.NewSource(4))
	for _, hn := range old.all() {
		for i := range hn.Out {
			hn.Out[i] = rng.NormFloat64()
		}
		for i := range hn.Lin {
			hn.Lin[i] += rng.NormFloat64()
		}
	}
	n, ok := spec.Upgrade(old, 1)
	if !ok || n.Validate(spec) != nil {
		t.Fatal("upgrade failed")
	}
	nOld, nNew := len(policy.AttackFeatureNamesV2), policy.FeatureCount(policy.HeadAttack)
	if nNew != nOld+2 {
		t.Fatalf("attack features %d -> %d", nOld, nNew)
	}
	var oldOpts, newOpts [][]float64
	for k := 0; k < 3; k++ {
		o := make([]float64, nOld)
		for j := range o {
			o[j] = rng.Float64()
		}
		oldOpts = append(oldOpts, o)
		newOpts = append(newOpts, append(append([]float64(nil), o...), 0, 0))
	}
	a, b := old.Probs(int(policy.HeadAttack), oldOpts), n.Probs(int(policy.HeadAttack), newOpts)
	for k := range a {
		if math.Abs(a[k]-b[k]) > 1e-12 {
			t.Fatalf("attack changed: %v vs %v", a, b)
		}
	}
}

// A feature scale of 1 plays exactly as before; another scales only that
// head's feature, and the recorded step holds the options as scored, with
// the probe's probability of the choice equal to the recorded one (so
// training recomputes the same probability it played with).
func TestSamplerScaleAndProbe(t *testing.T) {
	spec := TacticsSpec()
	n := New(spec, 3)
	rng := rand.New(rand.NewSource(9))
	for _, hn := range n.all() {
		for i := range hn.Out {
			hn.Out[i] = rng.NormFloat64()
		}
	}
	nf := policy.FeatureCount(policy.HeadAttack)
	opts := make([][]float64, 4)
	for i := range opts {
		opts[i] = make([]float64, nf)
		for j := range opts[i] {
			opts[i][j] = rng.Float64()
		}
	}
	play := func(sc map[int]FeatureScale) (*Sampler, []float64) {
		var probe []float64
		s := &Sampler{Net: n, Rng: rand.New(rand.NewSource(1)), Scale: sc,
			Probe: func(h int, o [][]float64, p []float64, c int) { probe = append([]float64(nil), p...) }}
		for k := 0; k < 20; k++ {
			s.PickHead(int(policy.HeadAttack), opts)
		}
		return s, probe
	}
	a, pa := play(nil)
	b, pb := play(map[int]FeatureScale{int(policy.HeadAttack): {Feature: policy.FeatHint, By: 1}})
	for i := range a.Steps {
		if a.Steps[i].Chosen != b.Steps[i].Chosen || a.Steps[i].P != b.Steps[i].P {
			t.Fatal("factor 1 changed play")
		}
	}
	for i := range pa {
		if pa[i] != pb[i] {
			t.Fatal("factor 1 changed probabilities")
		}
	}
	c, pc := play(map[int]FeatureScale{int(policy.HeadAttack): {Feature: policy.FeatHint, By: 0.5}})
	last := c.Steps[len(c.Steps)-1]
	if last.Options[0][policy.FeatHint] != opts[0][policy.FeatHint]*0.5 || opts[0][policy.FeatHint] == last.Options[0][policy.FeatHint] {
		t.Fatal("recorded options should be the scaled ones, and the caller's untouched")
	}
	if pc[last.Chosen] != last.P {
		t.Fatalf("probe %v vs recorded %v", pc[last.Chosen], last.P)
	}
	recomputed, _ := n.Heads[policy.HeadAttack].probs(last.Options)
	if math.Abs(recomputed[last.Chosen]-last.P) > 1e-12 {
		t.Fatal("training would recompute a different probability")
	}
	other := &Sampler{Net: n, Rng: rand.New(rand.NewSource(1)), Scale: map[int]FeatureScale{int(policy.HeadAttack): {Feature: policy.FeatHint, By: 0}}}
	ro := [][]float64{make([]float64, policy.FeatureCount(policy.HeadRig)), make([]float64, policy.FeatureCount(policy.HeadRig))}
	ro[0][0], ro[1][1] = 1, 1
	plain := &Sampler{Net: n, Rng: rand.New(rand.NewSource(1))}
	for k := 0; k < 10; k++ {
		if other.PickHead(int(policy.HeadRig), ro) != plain.PickHead(int(policy.HeadRig), ro) {
			t.Fatal("the attack factor changed another head")
		}
	}
}
