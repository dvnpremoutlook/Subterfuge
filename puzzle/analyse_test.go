package puzzle

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"tidebound/policy"
)

const synF = 26

// synDecision builds a traced decision: attack options with the given
// features and labels ("win", "lose", "unknown"), then hold; probabilities
// from the given scores (hold scores 0).
func synDecision(id, lineage, split string, feats [][]float64, labels []string, scores []float64) TraceDecision {
	d := TraceDecision{Kind: "decision", PuzzleID: id, Collection: "natural", Split: split, Lineage: lineage, Temp: 1}
	all := append(append([]float64(nil), scores...), 0)
	mx := math.Inf(-1)
	for _, s := range all {
		mx = math.Max(mx, s)
	}
	z := 0.0
	for _, s := range all {
		z += math.Exp(s - mx)
	}
	for i, f := range feats {
		x := make([]float64, synF)
		x[0] = 1
		copy(x[1:], f)
		d.Options = append(d.Options, TraceOption{Index: i, Class: "crew", Target: i, Features: x, Score: scores[i], Lin: scores[i],
			P: math.Exp(scores[i]-mx) / z, Pipeline: Label{Status: labels[i]}, EngineNoEscort: Label{Status: labels[i]}})
	}
	h := make([]float64, synF)
	h[0], h[19] = 1, 1
	na := Label{Status: "n/a"}
	d.Options = append(d.Options, TraceOption{Index: len(feats), Class: "hold", Target: -1, Features: h, P: math.Exp(-mx) / z,
		Pipeline: na, EngineNoEscort: na})
	d.Chosen = len(d.Options) - 1
	return d
}

func analyseSyn(t *testing.T, ds []TraceDecision) *Analysis {
	t.Helper()
	a, err := Analyse(nil, ds, AnalyseOptions{Labels: []string{"pipeline"}, Boot: 200, Steps: 200})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func probe(t *testing.T, a *Analysis, name string) ProbeResult {
	t.Helper()
	for _, p := range a.Groups[0].Labels[0].Probes {
		if p.Scorer == name {
			return p
		}
	}
	t.Fatalf("no probe %s", name)
	return ProbeResult{}
}

// Winners have the larger feature 1: every probe finds it out of fold, and a
// network scoring the opposite way ranks below uniform.
func TestAnalyseSeparable(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var ds []TraceDecision
	for i := 0; i < 120; i++ {
		var fs [][]float64
		var labs []string
		var sc []float64
		for k := 0; k < 4; k++ {
			f := []float64{rng.Float64(), rng.Float64(), rng.Float64()}
			fs = append(fs, f)
			sc = append(sc, -f[0])
		}
		for k := range fs {
			rank := 0
			for _, g := range fs {
				if g[0] > fs[k][0] {
					rank++
				}
			}
			labs = append(labs, map[bool]string{true: "win", false: "lose"}[rank < 2])
		}
		ds = append(ds, synDecision(fmt.Sprintf("p%d", i), fmt.Sprintf("game-%d", i/4), "dev", fs, labs, sc))
	}
	a := analyseSyn(t, ds)
	for _, n := range []string{"linear:all", "linear:mechanics", "mlp:all", "mlp:mechanics"} {
		if p := probe(t, a, n); p.Concordance < 0.95 || p.Top1 < 0.95 {
			t.Errorf("%s: %+v", n, p)
		}
	}
	if p := probe(t, a, "network"); p.Concordance > 0.01 || p.Top1 > 0.01 {
		t.Errorf("reversed network: %+v", p)
	}
	if p := probe(t, a, "uniform"); p.Concordance != 0.5 || math.Abs(p.Top1-0.5) > 1e-12 {
		t.Errorf("uniform: %+v", p)
	}
	c := a.Groups[0].Labels[0].Contrasts[0]
	if c.Feature != "f1" || c.Mean <= 0 || c.CI[0] <= 0 || c.Positive != 1 {
		t.Errorf("top contrast %+v", c)
	}
}

// A win and a lose with the same features in every decision: the
// collisions say so and no probe can rank better than chance.
func TestAnalyseAliased(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	var ds []TraceDecision
	for i := 0; i < 60; i++ {
		f := []float64{rng.Float64(), rng.Float64()}
		ds = append(ds, synDecision(fmt.Sprintf("p%d", i), fmt.Sprintf("game-%d", i/3), "dev",
			[][]float64{f, f}, []string{"win", "lose"}, []float64{1, 1}))
	}
	a := analyseSyn(t, ds)
	c := a.Groups[0].Labels[0].Collisions[0]
	if c.Conflicting != 60 || c.ConflictWithin != 60 || c.NearLoseShare != 1 || c.NearWithin != 0 {
		t.Fatalf("collisions %+v", c)
	}
	for _, p := range a.Groups[0].Labels[0].Probes {
		if p.Concordance != 0.5 || p.Top1 != 0.5 {
			t.Errorf("%s ranks aliased options: %+v", p.Scorer, p)
		}
	}
}

// Pure-noise labels repeated in near copies of each position (as enhanced
// variants are): with copies on both sides of a fold, the nonlinear probe
// memorises them; grouped by lineage it can't.
func TestAnalyseGroupedLeakage(t *testing.T) {
	build := func(grouped bool) []TraceDecision {
		rng := rand.New(rand.NewSource(3))
		var ds []TraceDecision
		for g := 0; g < 30; g++ {
			var base [][]float64
			var labs []string
			for k := 0; k < 4; k++ {
				f := make([]float64, 8)
				for j := range f {
					f[j] = rng.Float64()
				}
				base = append(base, f)
			}
			labs = []string{"win", "lose", "win", "lose"}
			rng.Shuffle(4, func(i, j int) { labs[i], labs[j] = labs[j], labs[i] })
			for v := 0; v < 6; v++ {
				var fs [][]float64
				for _, b := range base {
					f := append([]float64(nil), b...)
					for j := range f {
						f[j] += 0.005 * rng.NormFloat64()
					}
					fs = append(fs, f)
				}
				lin := fmt.Sprintf("game-%d", g)
				if !grouped {
					lin = fmt.Sprintf("game-%d-%d", g, v)
				}
				ds = append(ds, synDecision(fmt.Sprintf("p%d-%d", g, v), lin, "dev", fs, labs, []float64{0, 0, 0, 0}))
			}
		}
		return ds
	}
	g, u := probe(t, analyseSyn(t, build(true)), "mlp:all"), probe(t, analyseSyn(t, build(false)), "mlp:all")
	t.Logf("grouped %.3f, leaking %.3f", g.Concordance, u.Concordance)
	if g.Concordance > 0.62 || u.Concordance < g.Concordance+0.15 {
		t.Fatalf("grouped %+v\nleaking %+v", g, u)
	}
	// and the folds themselves never split a lineage
	rs := reduce(build(true), "pipeline")
	fold := map[string]int{}
	for _, r := range rs {
		k := foldOf(r.lineage, 5, 1)
		if f, ok := fold[r.lineage]; ok && f != k {
			t.Fatal("lineage split across folds")
		}
		fold[r.lineage] = k
	}
}

// Only the requested split is read, the test split never; single options,
// zero attack mass and unknown labels are counted, not ranked.
func TestAnalyseSplitsAndEdges(t *testing.T) {
	two := [][]float64{{0.1}, {0.9}}
	ds := []TraceDecision{
		synDecision("a", "g1", "dev", two, []string{"win", "lose"}, []float64{0, 0}),
		synDecision("b", "g2", "dev", two, []string{"win", "unknown"}, []float64{0, 0}),
		synDecision("c", "g3", "dev", nil, nil, nil),                                       // hold only
		synDecision("d", "g4", "dev", two, []string{"win", "lose"}, []float64{-800, -800}), // all mass on hold
		synDecision("t", "g5", "test", two, []string{"win", "lose"}, []float64{0, 0}),
		synDecision("v", "g6", "validation", two, []string{"win", "lose"}, []float64{0, 0}),
	}
	if _, err := Analyse(nil, ds, AnalyseOptions{Split: "test"}); err == nil || !strings.Contains(err.Error(), "test") {
		t.Fatalf("test split read: %v", err)
	}
	a := analyseSyn(t, ds)
	g := a.Groups[0]
	if g.Decisions != 4 || a.Excluded["test"] != 1 || a.Excluded["validation"] != 1 || g.Singles != 1 {
		t.Fatalf("%+v excluded %v", g, a.Excluded)
	}
	if math.Abs(g.MeanInvK-(1.0/3+1.0/3+1+1.0/3)/4) > 1e-12 || math.Abs(g.InvMeanK-4.0/10) > 1e-12 {
		t.Fatalf("uniform summaries %v %v", g.MeanInvK, g.InvMeanK)
	}
	l := g.Labels[0]
	if l.Counts["win"] != 3 || l.Counts["lose"] != 2 || l.Counts["unknown"] != 1 || l.Mixed != 2 {
		t.Fatalf("%+v", l)
	}
	all := l.Hold[0]
	if all.Category != "all" || all.Decisions != 3 || all.ZeroA != 1 {
		t.Fatalf("hold %+v", all)
	}
	// b: one third each; unknown mass a third, win given attack a half
	if math.Abs(all.Unknown-1.0/9) > 1e-9 {
		t.Fatalf("unknown mass %v", all.Unknown)
	}
	if _, err := Analyse(nil, ds, AnalyseOptions{Labels: []string{"nope"}}); err == nil {
		t.Fatal("unknown label kind accepted")
	}
}

// The frozen probe scores exactly as the offline linear ranker it was fit
// as, ranks the synthetic winners first, and is only fit on dev.
func TestFitProbe(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	var ds []TraceDecision
	for i := 0; i < 80; i++ {
		var fs [][]float64
		for k := 0; k < 4; k++ {
			fs = append(fs, []float64{rng.Float64(), rng.Float64()})
		}
		labs := []string{"lose", "lose", "lose", "lose"}
		best := 0
		for k := range fs {
			if fs[k][1] < fs[best][1] { // feature 2 (travel): shorter wins
				best = k
			}
		}
		labs[best] = "win"
		ds = append(ds, synDecision(fmt.Sprintf("p%d", i), fmt.Sprintf("game-%d", i/4), "dev", fs, labs, []float64{0, 0, 0, 0}))
	}
	hs := []TraceHeader{{Kind: "header", Schema: TraceSchema, FeatureNames: policy.AttackFeatureNames, TacticsRev: 4}}
	opt := AnalyseOptions{Steps: 200}
	p, err := FitProbe(hs, ds, opt, ProbeSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Collection != "natural" || p.Label != "pipeline" || p.FeatureSet != "mechanics" || p.Decisions != 80 || p.Lineages != 20 || p.Check() != nil {
		t.Fatalf("%+v", p)
	}
	for _, j := range p.Features {
		if j == 9 || j == 11 {
			t.Fatal("mechanics probe reads the hint")
		}
	}
	opt.defaults()
	rk := fitRanker(reduce(ds, "pipeline"), p.Features, "linear", opt, opt.Seed)
	for _, d := range ds {
		r := reduce([]TraceDecision{d}, "pipeline")[0]
		off := rk.scores(r)
		top := 0
		for k, o := range d.Options {
			if s := p.Score(o.Features); math.Abs(s-off[k]) > 1e-12 {
				t.Fatalf("frozen %v, offline %v", s, off[k])
			}
			if k < len(d.Options)-1 && p.Score(o.Features) > p.Score(d.Options[top].Features) {
				top = k
			}
		}
		if d.Options[top].Pipeline.Status != "win" {
			t.Fatalf("%s: probe's top option is a %s", d.PuzzleID, d.Options[top].Pipeline.Status)
		}
	}
	q, _ := FitProbe(hs, ds, AnalyseOptions{Steps: 200}, ProbeSpec{})
	if q.Hash != p.Hash {
		t.Fatal("probe fit not repeatable")
	}
	for _, sp := range []string{"validation", "test"} {
		if _, err := FitProbe(hs, ds, AnalyseOptions{Split: sp}, ProbeSpec{}); err == nil {
			t.Fatalf("fit on %s", sp)
		}
	}
}
