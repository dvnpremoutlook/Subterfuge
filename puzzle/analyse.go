package puzzle

// Offline analysis of attack-decision traces (tidepuzzle evaluate -trace):
// is the information to tell winning from losing options in the features
// the attack head sees, does the network use it, and why does it hold?
// Read-only: it fits small probes on the traces and changes nothing else.
//
//	A  collisions: options with the same (or nearly the same) features but
//	   different labels: no function of those features can separate them
//	B  contrasts: per feature, winners minus losers within mixed decisions
//	C  probes: pairwise rankers fit on grouped folds (out of fold), against
//	   the network's own scores, the hint and uniform choice
//	D  hold: how much probability the head keeps on "launch nothing" and
//	   how much of the rest goes to winning options
//
// Folds and bootstrap resamples are by lineage (the source game), so variants
// of a position never sit on both sides. Only one split is read (dev by
// default); the test split is refused.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"

	"tidebound/arena"
	"tidebound/policy"
)

// AnalysisSchema versions the analysis JSON.
const AnalysisSchema = 1

// TraceLabels are the label kinds a trace option carries, the main one first.
var TraceLabels = []string{"pipeline", "engine_no_escort", "engine_best_escort", "static_no_escort", "static_best_escort"}

// MechanicsDrop: features derived from the heuristic (its rank and its pick),
// left out of the "mechanics" feature set.
var MechanicsDrop = []int{9, 11}

type AnalyseOptions struct {
	Split   string   // the one split read: dev (default) or validation; never test
	Labels  []string // label kinds to analyse (default TraceLabels)
	Folds   int      // grouped folds (default 5)
	Boot    int      // lineage bootstrap resamples (default 1000)
	Seed    int64    // folds, bootstrap and probe initialisation (default 1)
	NearTol float64  // near collision: largest feature difference (L∞, default 0.02)
	Steps   int      // probe training steps (default 300)
	Hidden  int      // nonlinear probe hidden units (default 32)
	// Frozen, when set, is also scored as "frozen-probe" (e.g. a probe fit
	// on dev, checked on validation).
	Frozen *policy.AttackProbe
}

func (o *AnalyseOptions) defaults() {
	if o.Split == "" {
		o.Split = "dev"
	}
	if len(o.Labels) == 0 {
		o.Labels = TraceLabels
	}
	if o.Folds <= 1 {
		o.Folds = 5
	}
	if o.Boot <= 0 {
		o.Boot = 1000
	}
	if o.Seed == 0 {
		o.Seed = 1
	}
	if o.NearTol <= 0 {
		o.NearTol = 0.02
	}
	if o.Steps <= 0 {
		o.Steps = 300
	}
	if o.Hidden <= 0 {
		o.Hidden = 32
	}
}

type Analysis struct {
	Schema       int            `json:"schema_version"`
	Split        string         `json:"split"`
	Excluded     map[string]int `json:"excluded_decisions"` // by split: decisions not read
	Headers      []TraceHeader  `json:"trace_headers"`
	FeatureNames []string       `json:"feature_names"`
	Folds        int            `json:"folds"`
	Boot         int            `json:"bootstrap"`
	Seed         int64          `json:"seed"`
	NearTol      float64        `json:"near_tolerance"`
	Groups       []GroupResult  `json:"collections"` // natural, enhanced, ... never pooled
}

type GroupResult struct {
	Collection string `json:"collection"`
	Decisions  int    `json:"decisions"`
	Puzzles    int    `json:"puzzles"`
	Lineages   int    `json:"lineages"`
	Options    int    `json:"options"`
	Singles    int    `json:"single_option_decisions"` // hold only
	// the two uniform summaries over all decisions (hold included in K):
	// the mean of 1/K and 1/(mean K); they differ because K varies
	MeanInvK float64       `json:"uniform_mean_inv_k"`
	InvMeanK float64       `json:"uniform_inv_mean_k"`
	Labels   []LabelResult `json:"labels"`
}

type LabelResult struct {
	Label      string         `json:"label"`
	Counts     map[string]int `json:"attack_option_labels"` // win | lose | unknown
	Mixed      int            `json:"mixed_decisions"`      // a win and a lose among the attack options
	Lineages   int            `json:"mixed_lineages"`
	Collisions []CollisionSet `json:"collisions"`
	Contrasts  []Contrast     `json:"contrasts"`
	Probes     []ProbeResult  `json:"probes"`
	Hold       []HoldRow      `json:"hold"`
}

type CollisionSet struct {
	Features        string             `json:"features"`         // all | mechanics
	Known           int                `json:"known_options"`    // attack options labelled win or lose
	SharedVectors   int                `json:"shared_vectors"`   // feature vectors held by more than one known option
	Conflicting     int                `json:"conflicting"`      // of those, held by a win and a lose
	ConflictOptions int                `json:"conflict_options"` // known options in a conflicting vector
	ConflictWithin  int                `json:"conflict_within"`  // conflicting vectors with a win and a lose in the same decision
	NearPairs       int                `json:"near_pairs"`       // win-lose pairs within the tolerance, not identical
	NearWithin      int                `json:"near_within"`      // of those, in the same decision
	NearLoseShare   float64            `json:"near_lose_share"`  // wins with a lose within the tolerance, share of wins
	Examples        []CollisionExample `json:"examples,omitempty"`
}

type CollisionExample struct {
	Kind    string   `json:"kind"` // exact | near
	Win     string   `json:"win"`  // puzzle#pick/option
	Lose    string   `json:"lose"`
	Differs []string `json:"differs,omitempty"` // near: features that differ, "name: win vs lose"
}

type Contrast struct {
	Feature  string     `json:"feature"`
	Mean     float64    `json:"mean"` // winners minus losers, mean over mixed decisions
	CI       [2]float64 `json:"ci95"`
	Std      float64    `json:"standardised"`   // Mean over the feature's spread among known options
	Positive float64    `json:"positive_share"` // decisions with a positive contrast, of those with a non-zero one
	Zero     float64    `json:"zero_share"`     // decisions where it doesn't differ
}

type ProbeResult struct {
	Scorer      string      `json:"scorer"` // uniform | hint | network | linear:<set> | mlp:<set>
	Decisions   int         `json:"decisions"`
	Concordance float64     `json:"concordance"` // per decision: share of (win, lose) pairs ranked right, ties half
	ConcCI      [2]float64  `json:"concordance_ci95"`
	Top1        float64     `json:"top1"` // per decision: the top-ranked option wins (ties shared); uniform W/K
	Top1CI      [2]float64  `json:"top1_ci95"`
	VsNetwork   *[3]float64 `json:"concordance_minus_network,omitempty"` // mean, ci95
}

type HoldRow struct {
	Category   string     `json:"category"`
	Decisions  int        `json:"decisions"`
	H          float64    `json:"p_hold"`
	HCI        [2]float64 `json:"p_hold_ci95"`
	A          float64    `json:"p_attack"`
	W          float64    `json:"p_win"`
	Unknown    float64    `json:"p_unknown"`
	WOverA     float64    `json:"p_win_given_attack"` // decisions with attack mass only
	WOverACI   [2]float64 `json:"p_win_given_attack_ci95"`
	ZeroA      int        `json:"zero_attack_mass"`
	Uniform    float64    `json:"uniform_win_given_attack"` // wins / attack options
	HoldArgmax float64    `json:"hold_argmax"`
	HoldTaken  float64    `json:"hold_taken"`
}

// ReadTraces reads trace files: header lines and decision lines.
func ReadTraces(paths []string) ([]TraceHeader, []TraceDecision, error) {
	var hs []TraceHeader
	var ds []TraceDecision
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		line := 0
		for sc.Scan() {
			line++
			var k struct {
				Kind string `json:"kind"`
			}
			b := sc.Bytes()
			if err := json.Unmarshal(b, &k); err != nil {
				f.Close()
				return nil, nil, fmt.Errorf("%s:%d: %v", p, line, err)
			}
			switch k.Kind {
			case "header":
				var h TraceHeader
				if err := json.Unmarshal(b, &h); err != nil {
					f.Close()
					return nil, nil, fmt.Errorf("%s:%d: %v", p, line, err)
				}
				if h.Schema != TraceSchema {
					f.Close()
					return nil, nil, fmt.Errorf("%s: trace schema %d, this build reads %d", p, h.Schema, TraceSchema)
				}
				hs = append(hs, h)
			case "decision":
				var d TraceDecision
				if err := json.Unmarshal(b, &d); err != nil {
					f.Close()
					return nil, nil, fmt.Errorf("%s:%d: %v", p, line, err)
				}
				ds = append(ds, d)
			default:
				f.Close()
				return nil, nil, fmt.Errorf("%s:%d: unknown line kind %q", p, line, k.Kind)
			}
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, nil, err
		}
	}
	for _, h := range hs[min(1, len(hs)):] {
		if strings.Join(h.FeatureNames, ",") != strings.Join(hs[0].FeatureNames, ",") {
			return nil, nil, fmt.Errorf("traces with different features (tactics rev %d and %d)", hs[0].TacticsRev, h.TacticsRev)
		}
	}
	return hs, ds, nil
}

// LabelOf picks one of an option's labels by kind.
func (o TraceOption) LabelOf(kind string) Label {
	switch kind {
	case "pipeline":
		return o.Pipeline
	case "engine_no_escort":
		return o.EngineNoEscort
	case "engine_best_escort":
		return o.EngineBestEscort
	case "static_no_escort":
		return o.StaticNoEscort
	case "static_best_escort":
		return o.StaticBestEscort
	}
	return Label{Status: "unknown", Why: "no label " + kind}
}

// Analyse runs A-D on the traced decisions of one split, per collection.
func Analyse(hs []TraceHeader, ds []TraceDecision, opt AnalyseOptions) (*Analysis, error) {
	opt.defaults()
	if opt.Split == "test" {
		return nil, fmt.Errorf("the test split is held out: analyse dev (or validation)")
	}
	for _, l := range opt.Labels {
		if (TraceOption{}).LabelOf(l).Why == "no label "+l {
			return nil, fmt.Errorf("unknown label %q (have %s)", l, strings.Join(TraceLabels, ", "))
		}
	}
	a := &Analysis{Schema: AnalysisSchema, Split: opt.Split, Excluded: map[string]int{}, Headers: hs,
		Folds: opt.Folds, Boot: opt.Boot, Seed: opt.Seed, NearTol: opt.NearTol}
	if len(hs) > 0 {
		a.FeatureNames = hs[0].FeatureNames
	}
	by := map[string][]TraceDecision{}
	var colls []string
	for _, d := range ds {
		if d.Split != opt.Split {
			a.Excluded[d.Split]++
			continue
		}
		if by[d.Collection] == nil {
			colls = append(colls, d.Collection)
		}
		by[d.Collection] = append(by[d.Collection], d)
	}
	sort.Strings(colls)
	for _, c := range colls {
		a.Groups = append(a.Groups, analyseGroup(c, by[c], a.FeatureNames, opt))
	}
	return a, nil
}

func analyseGroup(coll string, ds []TraceDecision, names []string, opt AnalyseOptions) GroupResult {
	g := GroupResult{Collection: coll, Decisions: len(ds)}
	puz, lin := map[string]bool{}, map[string]bool{}
	sumK, sumInv := 0.0, 0.0
	for _, d := range ds {
		puz[d.PuzzleID], lin[d.Lineage] = true, true
		g.Options += len(d.Options)
		if len(d.Options) == 1 {
			g.Singles++
		}
		sumK += float64(len(d.Options))
		sumInv += 1 / float64(max(1, len(d.Options)))
	}
	g.Puzzles, g.Lineages = len(puz), len(lin)
	if len(ds) > 0 {
		g.MeanInvK, g.InvMeanK = sumInv/float64(len(ds)), float64(len(ds))/sumK
	}
	for _, l := range opt.Labels {
		g.Labels = append(g.Labels, analyseLabel(l, ds, names, opt))
	}
	return g
}

// a decision reduced to what one label kind needs
type rdec struct {
	id      string
	lineage string
	pick    int
	feas    bool
	temp    float64
	chosen  int
	hold    int // index of the hold option, -1 if none
	opts    []ropt
}

type ropt struct {
	idx   int
	f     []float64
	lab   int8 // 1 win, 0 lose, -1 unknown, -2 n/a (hold)
	p     float64
	score float64
}

func reduce(ds []TraceDecision, kind string) []rdec {
	out := make([]rdec, 0, len(ds))
	for _, d := range ds {
		r := rdec{id: d.PuzzleID, lineage: d.Lineage, pick: d.Pick, feas: d.Feasible, temp: d.Temp, chosen: d.Chosen, hold: -1}
		for i, o := range d.Options {
			lab := int8(-1)
			switch o.LabelOf(kind).Status {
			case "win":
				lab = 1
			case "lose":
				lab = 0
			case "n/a":
				lab = -2
			}
			if o.Class == "hold" {
				r.hold, lab = i, -2
			}
			r.opts = append(r.opts, ropt{idx: o.Index, f: o.Features, lab: lab, p: o.P, score: o.Score})
		}
		out = append(out, r)
	}
	return out
}

func (r rdec) counts() (w, l int) {
	for _, o := range r.opts {
		switch o.lab {
		case 1:
			w++
		case 0:
			l++
		}
	}
	return
}

func analyseLabel(kind string, ds []TraceDecision, names []string, opt AnalyseOptions) LabelResult {
	rs := reduce(ds, kind)
	lr := LabelResult{Label: kind, Counts: map[string]int{}}
	var mixed []rdec
	ml := map[string]bool{}
	for _, r := range rs {
		for _, o := range r.opts {
			switch o.lab {
			case 1:
				lr.Counts["win"]++
			case 0:
				lr.Counts["lose"]++
			case -1:
				lr.Counts["unknown"]++
			}
		}
		if w, l := r.counts(); w > 0 && l > 0 {
			mixed = append(mixed, r)
			ml[r.lineage] = true
		}
	}
	lr.Mixed, lr.Lineages = len(mixed), len(ml)
	nf := 0
	if len(rs) > 0 && len(rs[0].opts) > 0 {
		nf = len(rs[0].opts[0].f)
	}
	all, mech := featureSet(nf, nil), featureSet(nf, MechanicsDrop)
	lr.Collisions = []CollisionSet{collisions("all", rs, all, names, opt.NearTol), collisions("mechanics", rs, mech, names, opt.NearTol)}
	lr.Contrasts = contrasts(mixed, rs, nf, names, opt)
	lr.Probes = probes(mixed, map[string][]int{"all": all, "mechanics": mech}, opt)
	lr.Hold = holdRows(rs, opt)
	return lr
}

func featureSet(n int, drop []int) []int {
	var s []int
	for j := 0; j < n; j++ {
		keep := true
		for _, d := range drop {
			keep = keep && d != j
		}
		if keep {
			s = append(s, j)
		}
	}
	return s
}

func fname(names []string, j int) string {
	if j < len(names) {
		return names[j]
	}
	return fmt.Sprintf("f%d", j)
}

// ---- A: collisions ----

type kopt struct {
	dec, opt int
	lab      int8
	f        []float64
}

func collisions(set string, rs []rdec, feats []int, names []string, tol float64) CollisionSet {
	cs := CollisionSet{Features: set}
	var known []kopt
	for di, r := range rs {
		for _, o := range r.opts {
			if o.lab == 0 || o.lab == 1 {
				v := make([]float64, len(feats))
				for k, j := range feats {
					v[k] = o.f[j]
				}
				known = append(known, kopt{di, o.idx, o.lab, v})
			}
		}
	}
	cs.Known = len(known)
	ref := func(k kopt) string { return fmt.Sprintf("%s#%d/%d", rs[k.dec].id, rs[k.dec].pick, k.opt) }
	key := func(v []float64) string {
		var b strings.Builder
		for _, x := range v {
			fmt.Fprintf(&b, "%.9g,", x)
		}
		return b.String()
	}
	byKey := map[string][]int{}
	var keys []string
	for i, k := range known {
		s := key(k.f)
		if byKey[s] == nil {
			keys = append(keys, s)
		}
		byKey[s] = append(byKey[s], i)
	}
	for _, s := range keys {
		m := byKey[s]
		if len(m) < 2 {
			continue
		}
		cs.SharedVectors++
		var wins, loses []int
		for _, i := range m {
			if known[i].lab == 1 {
				wins = append(wins, i)
			} else {
				loses = append(loses, i)
			}
		}
		if len(wins) == 0 || len(loses) == 0 {
			continue
		}
		cs.Conflicting++
		cs.ConflictOptions += len(m)
		within := false
		for _, w := range wins {
			for _, l := range loses {
				within = within || known[w].dec == known[l].dec
			}
		}
		if within {
			cs.ConflictWithin++
		}
		if len(cs.Examples) < 3 {
			cs.Examples = append(cs.Examples, CollisionExample{Kind: "exact", Win: ref(known[wins[0]]), Lose: ref(known[loses[0]])})
		}
	}
	nearWin := map[int]bool{}
	near := 0
	for i, a := range known {
		if a.lab != 1 {
			continue
		}
		for j, b := range known {
			if b.lab != 0 {
				continue
			}
			d, same := 0.0, true
			for k := range a.f {
				x := math.Abs(a.f[k] - b.f[k])
				d = math.Max(d, x)
				same = same && x == 0
				if d > tol {
					break
				}
			}
			if d > tol || same {
				continue
			}
			cs.NearPairs++
			nearWin[i] = true
			if a.dec == b.dec {
				cs.NearWithin++
			}
			if near < 3 {
				near++
				ex := CollisionExample{Kind: "near", Win: ref(a), Lose: ref(known[j])}
				for k := range a.f {
					if a.f[k] != b.f[k] {
						ex.Differs = append(ex.Differs, fmt.Sprintf("%s: %.4g vs %.4g", fname(names, feats[k]), a.f[k], b.f[k]))
					}
				}
				cs.Examples = append(cs.Examples, ex)
			}
		}
	}
	wins := 0
	for _, k := range known {
		if k.lab == 1 {
			wins++
		}
	}
	// exact conflicts count as near too
	for _, s := range keys {
		m := byKey[s]
		hasL := false
		for _, i := range m {
			hasL = hasL || known[i].lab == 0
		}
		for _, i := range m {
			if hasL && known[i].lab == 1 {
				nearWin[i] = true
			}
		}
	}
	if wins > 0 {
		cs.NearLoseShare = float64(len(nearWin)) / float64(wins)
	}
	return cs
}

// ---- lineage bootstrap ----

// clustered resamples lineages with replacement; v[i] belongs to g[i]. It
// returns the mean and a 95% percentile interval of the decision mean.
func clustered(v []float64, g []string, boot int, seed int64) (float64, [2]float64) {
	if len(v) == 0 {
		return math.NaN(), [2]float64{math.NaN(), math.NaN()}
	}
	idx := map[string]int{}
	var sums, ns []float64
	for i, x := range v {
		k, ok := idx[g[i]]
		if !ok {
			k = len(sums)
			idx[g[i]] = k
			sums, ns = append(sums, 0), append(ns, 0)
		}
		sums[k] += x
		ns[k]++
	}
	tot, n := 0.0, 0.0
	for k := range sums {
		tot, n = tot+sums[k], n+ns[k]
	}
	mean := tot / n
	rng := rand.New(rand.NewSource(seed))
	st := make([]float64, 0, boot)
	for b := 0; b < boot; b++ {
		s, m := 0.0, 0.0
		for range sums {
			k := rng.Intn(len(sums))
			s, m = s+sums[k], m+ns[k]
		}
		st = append(st, s/m)
	}
	sort.Float64s(st)
	return mean, [2]float64{st[int(0.025*float64(boot))], st[min(boot-1, int(0.975*float64(boot)))]}
}

// ---- B: contrasts ----

func contrasts(mixed, all []rdec, nf int, names []string, opt AnalyseOptions) []Contrast {
	// spread of each feature among known attack options
	sd := make([]float64, nf)
	var mu = make([]float64, nf)
	n := 0.0
	for _, r := range all {
		for _, o := range r.opts {
			if o.lab == 0 || o.lab == 1 {
				n++
				for j := 0; j < nf; j++ {
					mu[j] += o.f[j]
					sd[j] += o.f[j] * o.f[j]
				}
			}
		}
	}
	for j := range sd {
		if n > 0 {
			mu[j] /= n
			sd[j] = math.Sqrt(math.Max(0, sd[j]/n-mu[j]*mu[j]))
		}
	}
	var out []Contrast
	g := make([]string, len(mixed))
	for i, r := range mixed {
		g[i] = r.lineage
	}
	for j := 0; j < nf; j++ {
		v := make([]float64, len(mixed))
		pos, nz := 0, 0
		for i, r := range mixed {
			sw, sl, nw, nl := 0.0, 0.0, 0.0, 0.0
			for _, o := range r.opts {
				switch o.lab {
				case 1:
					sw, nw = sw+o.f[j], nw+1
				case 0:
					sl, nl = sl+o.f[j], nl+1
				}
			}
			v[i] = sw/nw - sl/nl
			if v[i] != 0 {
				nz++
				if v[i] > 0 {
					pos++
				}
			}
		}
		c := Contrast{Feature: fname(names, j)}
		if len(mixed) == 0 {
			continue
		}
		c.Mean, c.CI = clustered(v, g, opt.Boot, opt.Seed+int64(j))
		if sd[j] > 0 {
			c.Std = c.Mean / sd[j]
		}
		if nz > 0 {
			c.Positive = float64(pos) / float64(nz)
		}
		c.Zero = 1 - float64(nz)/float64(len(mixed))
		out = append(out, c)
	}
	sort.SliceStable(out, func(a, b int) bool { return math.Abs(out[a].Std) > math.Abs(out[b].Std) })
	return out
}

// ---- C: probes ----

// foldOf assigns a lineage to a fold by its hash, the same on every run.
func foldOf(lineage string, k int, seed int64) int {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:%s", seed, lineage)
	return int(h.Sum64() % uint64(k))
}

// scoreMetrics: per decision concordance and top-1 for one scoring of the
// known attack options (hold and unknown left out).
func scoreMetrics(r rdec, s []float64) (conc, top float64) {
	pairs, good := 0.0, 0.0
	best := math.Inf(-1)
	for i, o := range r.opts {
		if o.lab == 0 || o.lab == 1 {
			best = math.Max(best, s[i])
		}
	}
	tw, tn := 0.0, 0.0
	for i, a := range r.opts {
		if a.lab == 0 || a.lab == 1 {
			if s[i] == best {
				tn++
				if a.lab == 1 {
					tw++
				}
			}
		}
		if a.lab != 1 {
			continue
		}
		for j, b := range r.opts {
			if b.lab != 0 {
				continue
			}
			pairs++
			switch {
			case s[i] > s[j]:
				good++
			case s[i] == s[j]:
				good += 0.5
			}
		}
	}
	return good / pairs, tw / tn
}

func probes(mixed []rdec, sets map[string][]int, opt AnalyseOptions) []ProbeResult {
	if len(mixed) == 0 {
		return nil
	}
	g := make([]string, len(mixed))
	for i, r := range mixed {
		g[i] = r.lineage
	}
	eval := func(name string, sc func(i int) []float64) ProbeResult {
		cv, tv := make([]float64, len(mixed)), make([]float64, len(mixed))
		for i, r := range mixed {
			cv[i], tv[i] = scoreMetrics(r, sc(i))
		}
		p := ProbeResult{Scorer: name, Decisions: len(mixed)}
		p.Concordance, p.ConcCI = clustered(cv, g, opt.Boot, opt.Seed)
		p.Top1, p.Top1CI = clustered(tv, g, opt.Boot, opt.Seed)
		return p
	}
	const hintF = 11
	net := func(i int) []float64 {
		s := make([]float64, len(mixed[i].opts))
		for k, o := range mixed[i].opts {
			s[k] = o.score
		}
		return s
	}
	out := []ProbeResult{
		eval("uniform", func(i int) []float64 { return make([]float64, len(mixed[i].opts)) }),
		eval("hint", func(i int) []float64 {
			s := make([]float64, len(mixed[i].opts))
			for k, o := range mixed[i].opts {
				if hintF < len(o.f) {
					s[k] = o.f[hintF]
				}
			}
			return s
		}),
		eval("network", net),
	}
	netConc := make([]float64, len(mixed))
	for i, r := range mixed {
		netConc[i], _ = scoreMetrics(r, net(i))
	}
	vsNet := func(p *ProbeResult, sc func(i int) []float64) {
		d := make([]float64, len(mixed))
		for i, r := range mixed {
			c, _ := scoreMetrics(r, sc(i))
			d[i] = c - netConc[i]
		}
		m, ci := clustered(d, g, opt.Boot, opt.Seed)
		p.VsNetwork = &[3]float64{m, ci[0], ci[1]}
	}
	if fz := opt.Frozen; fz != nil {
		sc := func(i int) []float64 {
			s := make([]float64, len(mixed[i].opts))
			for k, o := range mixed[i].opts {
				s[k] = fz.Score(o.f)
			}
			return s
		}
		p := eval("frozen-probe", sc)
		vsNet(&p, sc)
		out = append(out, p)
	}
	var keys []string
	for k := range sets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, model := range []string{"linear", "mlp"} {
		for _, set := range keys {
			oof := outOfFold(mixed, sets[set], model, opt)
			sc := func(i int) []float64 { return oof[i] }
			p := eval(model+":"+set, sc)
			vsNet(&p, sc)
			out = append(out, p)
		}
	}
	return out
}

// outOfFold fits a pairwise ranker on all folds but one and scores the held
// out fold's decisions with it, for every fold.
func outOfFold(ds []rdec, feats []int, model string, opt AnalyseOptions) [][]float64 {
	out := make([][]float64, len(ds))
	fold := make([]int, len(ds))
	for i, r := range ds {
		fold[i] = foldOf(r.lineage, opt.Folds, opt.Seed)
	}
	var wg sync.WaitGroup
	for k := 0; k < opt.Folds; k++ {
		var train []rdec
		for i, r := range ds {
			if fold[i] != k {
				train = append(train, r)
			}
		}
		wg.Add(1)
		go func(k int, train []rdec) {
			defer wg.Done()
			rk := fitRanker(train, feats, model, opt, opt.Seed*1000+int64(k))
			for i, r := range ds {
				if fold[i] == k {
					out[i] = rk.scores(r)
				}
			}
		}(k, train)
	}
	wg.Wait()
	return out
}

// ranker scores options s(x) = a·z + v·tanh(W z + b) on standardised
// features z (a only for the linear probe).
type ranker struct {
	feats  []int
	mu, sd []float64
	a      []float64
	w      [][]float64
	b, v   []float64
}

func (rk *ranker) z(f []float64) []float64 {
	z := make([]float64, len(rk.feats))
	for k, j := range rk.feats {
		z[k] = (f[j] - rk.mu[k]) / rk.sd[k]
	}
	return z
}

func (rk *ranker) score(z []float64, hid []float64) float64 {
	s := 0.0
	for k, x := range z {
		s += rk.a[k] * x
	}
	for h := range rk.v {
		u := rk.b[h]
		for k, x := range z {
			u += rk.w[h][k] * x
		}
		hid[h] = math.Tanh(u)
		s += rk.v[h] * hid[h]
	}
	return s
}

func (rk *ranker) scores(r rdec) []float64 {
	s := make([]float64, len(r.opts))
	hid := make([]float64, len(rk.v))
	for i, o := range r.opts {
		s[i] = rk.score(rk.z(o.f), hid)
	}
	return s
}

func fitRanker(train []rdec, feats []int, model string, opt AnalyseOptions, seed int64) *ranker {
	nf := len(feats)
	rk := &ranker{feats: feats, mu: make([]float64, nf), sd: make([]float64, nf), a: make([]float64, nf)}
	// standardise on the training folds' known options only
	n := 0.0
	for _, r := range train {
		for _, o := range r.opts {
			if o.lab == 0 || o.lab == 1 {
				n++
				for k, j := range feats {
					rk.mu[k] += o.f[j]
					rk.sd[k] += o.f[j] * o.f[j]
				}
			}
		}
	}
	for k := range rk.mu {
		if n > 0 {
			rk.mu[k] /= n
			rk.sd[k] = math.Sqrt(math.Max(0, rk.sd[k]/n-rk.mu[k]*rk.mu[k]))
		}
		if rk.sd[k] < 1e-9 {
			rk.sd[k] = 1 // constant: z is 0
		}
	}
	H := 0
	if model == "mlp" {
		H = opt.Hidden
	}
	rng := rand.New(rand.NewSource(seed))
	rk.w, rk.b, rk.v = make([][]float64, H), make([]float64, H), make([]float64, H)
	for h := 0; h < H; h++ {
		rk.w[h] = make([]float64, nf)
		for k := range rk.w[h] {
			rk.w[h][k] = rng.NormFloat64() / math.Sqrt(float64(nf))
		}
		rk.v[h] = rng.NormFloat64() * 0.1
	}
	// training data: the known options of each decision, standardised;
	// each decision weighs the same, spread over its (win, lose) pairs
	type td struct {
		z   [][]float64
		lab []int8
		wt  float64
	}
	var data []td
	for _, r := range train {
		var d td
		w, l := r.counts()
		if w == 0 || l == 0 {
			continue
		}
		for _, o := range r.opts {
			if o.lab == 0 || o.lab == 1 {
				d.z = append(d.z, rk.z(o.f))
				d.lab = append(d.lab, o.lab)
			}
		}
		d.wt = 1 / float64(w*l)
		data = append(data, d)
	}
	if len(data) == 0 {
		return rk
	}
	nd := float64(len(data))
	const l2 = probeL2
	// Adam on the full batch
	params := [][]float64{rk.a, rk.b, rk.v}
	params = append(params, rk.w...)
	m1, m2 := make([][]float64, len(params)), make([][]float64, len(params))
	for i, p := range params {
		m1[i], m2[i] = make([]float64, len(p)), make([]float64, len(p))
	}
	lr := 0.05
	if H > 0 {
		lr = 0.01
	}
	grad := make([][]float64, len(params))
	for i, p := range params {
		grad[i] = make([]float64, len(p))
	}
	hid := make([]float64, H)
	for step := 1; step <= opt.Steps; step++ {
		for i := range grad {
			for k := range grad[i] {
				grad[i][k] = 0
			}
		}
		ga, gb, gv, gw := grad[0], grad[1], grad[2], grad[3:]
		for _, d := range data {
			s := make([]float64, len(d.z))
			hs := make([][]float64, len(d.z))
			for i, z := range d.z {
				s[i] = rk.score(z, hid)
				hs[i] = append([]float64(nil), hid...)
			}
			// dLoss/ds per option
			gs := make([]float64, len(d.z))
			for i := range d.z {
				if d.lab[i] != 1 {
					continue
				}
				for j := range d.z {
					if d.lab[j] != 0 {
						continue
					}
					// loss log(1+exp(-(s_i - s_j)))
					g := -d.wt / (1 + math.Exp(s[i]-s[j])) / nd
					gs[i] += g
					gs[j] -= g
				}
			}
			for i, z := range d.z {
				if gs[i] == 0 {
					continue
				}
				for k, x := range z {
					ga[k] += gs[i] * x
				}
				for h := 0; h < H; h++ {
					gv[h] += gs[i] * hs[i][h]
					gu := gs[i] * rk.v[h] * (1 - hs[i][h]*hs[i][h])
					gb[h] += gu
					for k, x := range z {
						gw[h][k] += gu * x
					}
				}
			}
		}
		for i, p := range params {
			for k := range p {
				g := grad[i][k] + l2*p[k]
				m1[i][k] = 0.9*m1[i][k] + 0.1*g
				m2[i][k] = 0.999*m2[i][k] + 0.001*g*g
				mh := m1[i][k] / (1 - math.Pow(0.9, float64(step)))
				vh := m2[i][k] / (1 - math.Pow(0.999, float64(step)))
				p[k] -= lr * mh / (math.Sqrt(vh) + 1e-8)
			}
		}
	}
	return rk
}

// ---- D: hold ----

func holdRows(rs []rdec, opt AnalyseOptions) []HoldRow {
	type cat struct {
		name string
		in   func(r rdec, w, l int) bool
	}
	cats := []cat{
		{"all", func(rdec, int, int) bool { return true }},
		{"winnable", func(_ rdec, w, _ int) bool { return w > 0 }},
		{"no_win_known", func(_ rdec, w, l int) bool { return w == 0 && l > 0 }},
		{"mixed", func(_ rdec, w, l int) bool { return w > 0 && l > 0 }},
		{"first_pick", func(r rdec, _, _ int) bool { return r.pick == 0 }},
		{"later_pick", func(r rdec, _, _ int) bool { return r.pick > 0 }},
		{"oracle_feasible", func(r rdec, _, _ int) bool { return r.feas }},
		{"oracle_infeasible", func(r rdec, _, _ int) bool { return !r.feas }},
	}
	var out []HoldRow
	for ci, c := range cats {
		row := HoldRow{Category: c.name}
		var hv, wav []float64
		var hg, wag []string
		sa, sw, su, su2, nu, am, ht := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
		for _, r := range rs {
			if len(r.opts) < 2 || r.hold < 0 {
				continue // single option: nothing to decide
			}
			w, l := r.counts()
			if !c.in(r, w, l) {
				continue
			}
			row.Decisions++
			h := r.opts[r.hold].p
			pw, pu := 0.0, 0.0
			nA := 0
			for _, o := range r.opts {
				switch o.lab {
				case 1:
					pw += o.p
				case -1:
					pu += o.p
				}
				if o.lab != -2 {
					nA++
				}
			}
			hv, hg = append(hv, h), append(hg, r.lineage)
			sa, sw, su = sa+(1-h), sw+pw, su+pu
			if 1-h > 1e-12 {
				wav, wag = append(wav, pw/(1-h)), append(wag, r.lineage)
			} else {
				row.ZeroA++
			}
			if nA > 0 {
				su2, nu = su2+float64(w)/float64(nA), nu+1
			}
			best := 0
			for i, o := range r.opts {
				if o.p > r.opts[best].p {
					best = i
				}
			}
			if best == r.hold {
				am++
			}
			if r.chosen == r.hold {
				ht++
			}
		}
		if row.Decisions == 0 {
			out = append(out, row)
			continue
		}
		n := float64(row.Decisions)
		row.H, row.HCI = clustered(hv, hg, opt.Boot, opt.Seed+int64(ci))
		row.A, row.W, row.Unknown = sa/n, sw/n, su/n
		if len(wav) > 0 {
			row.WOverA, row.WOverACI = clustered(wav, wag, opt.Boot, opt.Seed+int64(ci))
		}
		if nu > 0 {
			row.Uniform = su2 / nu
		}
		row.HoldArgmax, row.HoldTaken = am/n, ht/n
		out = append(out, row)
	}
	return out
}

// ---- text ----

func (a *Analysis) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "attack trace analysis — split %s (excluded: %v), %d grouped folds, %d lineage resamples, seed %d\n",
		a.Split, a.Excluded, a.Folds, a.Boot, a.Seed)
	for _, h := range a.Headers {
		fmt.Fprintf(&b, "trace: checkpoint %s, tactics rev %d, greedy %v, code %.12s\n", h.Checkpoint, h.TacticsRev, h.Greedy, h.Revision)
	}
	for _, g := range a.Groups {
		fmt.Fprintf(&b, "\n=== %s: %d decisions, %d puzzles, %d lineages, %d options, %d single-option\n", g.Collection, g.Decisions, g.Puzzles, g.Lineages, g.Options, g.Singles)
		fmt.Fprintf(&b, "uniform: mean of 1/K %.3f, 1/mean K %.3f\n", g.MeanInvK, g.InvMeanK)
		for _, l := range g.Labels {
			fmt.Fprintf(&b, "\n--- label %s: attack options win %d, lose %d, unknown %d; mixed decisions %d (%d lineages)\n",
				l.Label, l.Counts["win"], l.Counts["lose"], l.Counts["unknown"], l.Mixed, l.Lineages)
			b.WriteString("A collisions          known  shared  conflicting (options, same decision)  near win-lose pairs (same decision)  wins near a lose\n")
			for _, c := range l.Collisions {
				fmt.Fprintf(&b, "  %-18s %6d  %6d  %6d (%d, %d)  %24d (%d)  %20.1f%%\n", c.Features, c.Known, c.SharedVectors, c.Conflicting, c.ConflictOptions, c.ConflictWithin, c.NearPairs, c.NearWithin, 100*c.NearLoseShare)
				for _, e := range c.Examples {
					fmt.Fprintf(&b, "      %s: win %s, lose %s %s\n", e.Kind, e.Win, e.Lose, strings.Join(e.Differs, "; "))
				}
			}
			b.WriteString("B contrasts (winner − loser, mixed decisions; top 10 by standardised size)\n")
			for i, c := range l.Contrasts {
				if i == 10 {
					break
				}
				fmt.Fprintf(&b, "  %-22s %+8.4f [%+.4f, %+.4f]  std %+6.2f  positive %3.0f%%  no difference %3.0f%%\n", c.Feature, c.Mean, c.CI[0], c.CI[1], c.Std, 100*c.Positive, 100*c.Zero)
			}
			b.WriteString("C probes (mixed decisions, out of fold)  concordance             top-1                   minus network\n")
			for _, p := range l.Probes {
				vs := ""
				if p.VsNetwork != nil {
					vs = fmt.Sprintf("%+.3f [%+.3f, %+.3f]", p.VsNetwork[0], p.VsNetwork[1], p.VsNetwork[2])
				}
				fmt.Fprintf(&b, "  %-18s %4d  %.3f [%.3f, %.3f]   %.3f [%.3f, %.3f]   %s\n", p.Scorer, p.Decisions, p.Concordance, p.ConcCI[0], p.ConcCI[1], p.Top1, p.Top1CI[0], p.Top1CI[1], vs)
			}
			b.WriteString("D hold                 n    P(hold)               P(attack)  P(win)  P(unknown)  P(win|attack)          uniform  hold argmax  hold taken  zero attack\n")
			for _, h := range l.Hold {
				fmt.Fprintf(&b, "  %-18s %4d  %.3f [%.3f, %.3f]  %.3f      %.3f   %.3f       %.3f [%.3f, %.3f]   %.3f    %5.1f%%      %5.1f%%      %d\n",
					h.Category, h.Decisions, h.H, h.HCI[0], h.HCI[1], h.A, h.W, h.Unknown, h.WOverA, h.WOverACI[0], h.WOverACI[1], h.Uniform, 100*h.HoldArgmax, 100*h.HoldTaken, h.ZeroA)
			}
		}
	}
	return b.String()
}

// ProbeSpec says which probe FitProbe freezes.
type ProbeSpec struct {
	Collection string // natural (default)
	Label      string // pipeline (default)
	Features   string // mechanics (default) or all
}

// probeL2 is the ridge penalty every linear probe here is fit with.
const probeL2 = 1e-3

// FitProbe fits the linear pairwise probe on every mixed decision of one
// collection of the dev split (the grouped folds only estimate how well it
// generalises; the frozen probe uses all of them), and freezes it.
func FitProbe(hs []TraceHeader, ds []TraceDecision, opt AnalyseOptions, spec ProbeSpec) (*policy.AttackProbe, error) {
	opt.defaults()
	if spec.Collection == "" {
		spec.Collection = "natural"
	}
	if spec.Label == "" {
		spec.Label = "pipeline"
	}
	if spec.Features == "" {
		spec.Features = "mechanics"
	}
	if opt.Split != "dev" {
		return nil, fmt.Errorf("a probe is fit on the dev split only (got %q)", opt.Split)
	}
	if (TraceOption{}).LabelOf(spec.Label).Why == "no label "+spec.Label {
		return nil, fmt.Errorf("unknown label %q", spec.Label)
	}
	names := policy.AttackFeatureNames
	if len(hs) == 0 || strings.Join(hs[0].FeatureNames, ",") != strings.Join(names, ",") {
		return nil, fmt.Errorf("traces aren't of this build's attack features")
	}
	var sel []TraceDecision
	ids := map[string]bool{}
	for _, d := range ds {
		if d.Split == opt.Split && d.Collection == spec.Collection {
			sel = append(sel, d)
			ids[d.PuzzleID] = true
		}
	}
	var mixed []rdec
	lin := map[string]bool{}
	for _, r := range reduce(sel, spec.Label) {
		if w, l := r.counts(); w > 0 && l > 0 {
			mixed = append(mixed, r)
			lin[r.lineage] = true
		}
	}
	if len(mixed) == 0 {
		return nil, fmt.Errorf("no mixed decisions in %s %s", spec.Collection, opt.Split)
	}
	var feats []int
	switch spec.Features {
	case "mechanics":
		feats = featureSet(len(names), MechanicsDrop)
	case "all":
		feats = featureSet(len(names), nil)
	default:
		return nil, fmt.Errorf("feature set %q: mechanics or all", spec.Features)
	}
	rk := fitRanker(mixed, feats, "linear", opt, opt.Seed)
	var list []string
	for id := range ids {
		list = append(list, id)
	}
	sort.Strings(list)
	h := sha256.Sum256([]byte(strings.Join(list, "\n")))
	p := &policy.AttackProbe{Schema: policy.AttackProbeSchema, Kind: "attack_probe_linear", FeatureNames: names,
		TacticsRev: hs[0].TacticsRev, Features: feats, Mean: rk.mu, SD: rk.sd, Coef: rk.a,
		Label: spec.Label, Collection: spec.Collection, Split: opt.Split, FeatureSet: spec.Features, Seed: opt.Seed,
		Steps: opt.Steps, L2: probeL2, Decisions: len(mixed), Lineages: len(lin), SplitHash: hex.EncodeToString(h[:]),
		Source: arena.BuildRevision()}
	for _, t := range hs {
		p.Traces = append(p.Traces, fmt.Sprintf("checkpoint %s, code %s", t.Checkpoint, t.Revision))
	}
	p.Seal()
	return p, p.Check()
}
