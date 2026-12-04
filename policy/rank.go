package policy

// Diagnostic attack re-ranking (benchmarks only; nil in play and training).
//
// The network still decides whether to attack. Only which attack changes:
// the baseline pick's rank among the attack options, by the network's own
// probability, is kept, and the attack at that rank in another ordering
// (a frozen probe's scores, shorter travel, or the network's own as a no-op
// check) is launched instead. Greedy, the baseline attack has rank 0, so the
// top attack by the other ordering is taken. Sampling, this is a rank
// permutation: the attack mass, every hold probability and the multiset of
// conditional attack probabilities are unchanged, only their assignment to
// options, and the same random draw is used. Hold is never replaced.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
)

// AttackProbeSchema versions the frozen probe artifact.
const AttackProbeSchema = 1

// AttackProbe is a frozen linear ranker of attack options: score = Σ
// coef_k · (x[feat_k] − mean_k) / sd_k. It reads only the features the
// policy built (observation-safe); no intercept (a ranking within a decision
// doesn't need one).
type AttackProbe struct {
	Schema       int       `json:"schema_version"`
	Kind         string    `json:"kind"` // "attack_probe_linear"
	FeatureNames []string  `json:"feature_names"`
	TacticsRev   int       `json:"tactics_rev"`
	Features     []int     `json:"features"` // indices used, in order
	Mean         []float64 `json:"mean"`
	SD           []float64 `json:"sd"`
	Coef         []float64 `json:"coef"`
	// provenance of the fit
	Label      string   `json:"label"`
	Collection string   `json:"collection"`
	Split      string   `json:"split"`
	FeatureSet string   `json:"feature_set"`
	Seed       int64    `json:"seed"`
	Steps      int      `json:"steps"`
	L2         float64  `json:"l2"`
	Decisions  int      `json:"decisions"`
	Lineages   int      `json:"lineages"`
	SplitHash  string   `json:"split_fingerprint"` // sha256 of the sorted puzzle ids fit on
	Traces     []string `json:"traces"`            // trace headers: checkpoint, code revision
	Source     string   `json:"source_revision"`   // the build that fit it
	Hash       string   `json:"hash"`              // sha256 of the artifact with this field empty
}

// Seal computes the artifact's hash.
func (p *AttackProbe) Seal() {
	p.Hash = ""
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	p.Hash = hex.EncodeToString(h[:])
}

// Check fails closed: a probe built on other features, or edited, or
// malformed, is refused.
func (p *AttackProbe) Check() error {
	if p.Schema != AttackProbeSchema || p.Kind != "attack_probe_linear" {
		return fmt.Errorf("attack probe: schema %d kind %q, want %d attack_probe_linear", p.Schema, p.Kind, AttackProbeSchema)
	}
	if strings.Join(p.FeatureNames, ",") != strings.Join(AttackFeatureNames, ",") {
		return fmt.Errorf("attack probe: fit on other attack features (tactics rev %d)", p.TacticsRev)
	}
	n := len(p.Features)
	if n == 0 || len(p.Mean) != n || len(p.SD) != n || len(p.Coef) != n {
		return fmt.Errorf("attack probe: malformed (%d features, %d means, %d sds, %d coefficients)", n, len(p.Mean), len(p.SD), len(p.Coef))
	}
	for k, j := range p.Features {
		bad := func(x float64) bool { return math.IsNaN(x) || math.IsInf(x, 0) }
		if j < 0 || j >= len(AttackFeatureNames) || bad(p.Mean[k]) || bad(p.Coef[k]) || bad(p.SD[k]) || p.SD[k] <= 0 {
			return fmt.Errorf("attack probe: bad entry %d (feature %d)", k, j)
		}
	}
	want := p.Hash
	q := *p
	q.Seal()
	if q.Hash != want {
		return fmt.Errorf("attack probe: hash %.12s doesn't match its content (%.12s)", want, q.Hash)
	}
	return nil
}

// Score scores one option's features.
func (p *AttackProbe) Score(x []float64) float64 {
	s := 0.0
	for k, j := range p.Features {
		s += p.Coef[k] * (x[j] - p.Mean[k]) / p.SD[k]
	}
	return s
}

// LoadAttackProbe reads and checks a frozen probe.
func LoadAttackProbe(path string) (*AttackProbe, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p AttackProbe
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	if err := p.Check(); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return &p, nil
}

// Rank modes.
const (
	RankProbe  = "probe"  // the frozen probe's scores
	RankTravel = "travel" // shorter travel first
	RankPolicy = "policy" // the network's own order: must change nothing
)

// RankModes lists the modes.
var RankModes = []string{RankProbe, RankTravel, RankPolicy}

// AttackRanker re-ranks a side's attacks (see the top of this file). One per
// seat; Stats are merged after the games.
type AttackRanker struct {
	Mode  string
	Probe *AttackProbe
	// P must hold the attack head's probabilities for the decision being
	// re-ranked (set by the learner's probe hook just before).
	P     []float64
	Stats RankStats
}

// RankStats count what the re-ranking did. Decisions are attack-head
// decisions with at least one attack offered.
type RankStats struct {
	Decisions      int     `json:"decisions"`
	First          int     `json:"first_pick_decisions"`
	HoldKept       int     `json:"hold_kept"`        // the baseline held: kept
	Attacks        int     `json:"baseline_attacks"` // the baseline attacked
	Eligible       int     `json:"eligible"`         // of which with 2+ attacks to rank
	Changed        int     `json:"changed"`          // a different attack launched
	ChangedFirst   int     `json:"changed_first_pick"`
	ChangedLater   int     `json:"changed_later_pick"`
	TopAgree       int     `json:"top_agree"`               // eligible: the two orders agree on the top attack
	Displacement   float64 `json:"rank_displacement"`       // eligible: summed |rank of the launched attack in the network's order − baseline rank|
	EntropySum     float64 `json:"conditional_entropy_sum"` // eligible: H of the network's attack-conditional distribution (unchanged by a permutation)
	TopPSum        float64 `json:"conditional_top_p_sum"`
	OptionsSum     float64 `json:"attack_options_sum"`
	HoldViolations int     `json:"hold_violations"`       // must be 0
	Invalid        int     `json:"invalid_scores"`        // NaN or infinite scores, ranked last
	MissingP       int     `json:"missing_probabilities"` // no probabilities for the decision: must be 0
	// Samples: the first decisions as played, baseline and treatment at the
	// same state, for checking the gate by eye (capped).
	Samples []RankSample `json:"samples,omitempty"`
}

// RankSample is one re-ranked decision.
type RankSample struct {
	Pick     int       `json:"pick"`
	Options  int       `json:"options"`
	Hold     int       `json:"hold_index"`
	Baseline int       `json:"baseline"`
	Launched int       `json:"launched"`
	P        []float64 `json:"p"`
	Scores   []float64 `json:"scores,omitempty"` // the re-ranking's score per attack option (hold: 0)
}

// maxRankSamples caps RankStats.Samples per ranker and after merging.
const maxRankSamples = 40

// Merge adds o.
func (s *RankStats) Merge(o RankStats) {
	s.Decisions += o.Decisions
	s.First += o.First
	s.HoldKept += o.HoldKept
	s.Attacks += o.Attacks
	s.Eligible += o.Eligible
	s.Changed += o.Changed
	s.ChangedFirst += o.ChangedFirst
	s.ChangedLater += o.ChangedLater
	s.TopAgree += o.TopAgree
	s.Displacement += o.Displacement
	s.EntropySum += o.EntropySum
	s.TopPSum += o.TopPSum
	s.OptionsSum += o.OptionsSum
	s.HoldViolations += o.HoldViolations
	s.Invalid += o.Invalid
	s.MissingP += o.MissingP
	for _, x := range o.Samples {
		if len(s.Samples) < maxRankSamples {
			s.Samples = append(s.Samples, x)
		}
	}
}

// Rerank returns the option to launch instead of baseline at this pick.
func (r *AttackRanker) Rerank(opts [][]float64, baseline, pick int) int {
	var attacks []int
	for i, x := range opts {
		if x[FeatNoop] == 0 {
			attacks = append(attacks, i)
		}
	}
	if len(attacks) == 0 {
		return baseline
	}
	st := &r.Stats
	st.Decisions++
	if pick == 0 {
		st.First++
	}
	if baseline < 0 || baseline >= len(opts) || opts[baseline][FeatNoop] != 0 {
		st.HoldKept++
		r.sample(opts, pick, baseline, baseline, nil)
		return baseline // the gate: holding is the network's call
	}
	st.Attacks++
	if len(attacks) < 2 {
		return baseline
	}
	p := r.P
	if len(p) != len(opts) {
		st.MissingP++
		panic(fmt.Sprintf("attack ranker: %d probabilities for %d options", len(p), len(opts)))
	}
	st.Eligible++
	// the network's order: probability, then option order (as greedy breaks ties)
	orig := append([]int(nil), attacks...)
	sort.SliceStable(orig, func(a, b int) bool { return p[orig[a]] > p[orig[b]] })
	origRank := map[int]int{}
	for k, i := range orig {
		origRank[i] = k
	}
	r0 := origRank[baseline]
	score := func(i int) float64 {
		var s float64
		switch r.Mode {
		case RankProbe:
			s = r.Probe.Score(opts[i])
		case RankTravel:
			s = -opts[i][2] // travel_h/24
		default:
			s = p[i]
		}
		if math.IsNaN(s) || math.IsInf(s, 0) {
			st.Invalid++
			return math.Inf(-1)
		}
		return s
	}
	sc := map[int]float64{}
	for _, i := range attacks {
		sc[i] = score(i)
	}
	alt := append([]int(nil), orig...) // ties keep the network's order
	sort.SliceStable(alt, func(a, b int) bool { return sc[alt[a]] > sc[alt[b]] })
	out := alt[r0]
	m := 0.0
	for _, i := range attacks {
		m += p[i]
	}
	if m > 0 {
		h := 0.0
		for _, i := range attacks {
			if q := p[i] / m; q > 0 {
				h -= q * math.Log(q)
			}
		}
		st.EntropySum += h
		st.TopPSum += p[orig[0]] / m
	}
	st.OptionsSum += float64(len(attacks))
	if alt[0] == orig[0] {
		st.TopAgree++
	}
	st.Displacement += math.Abs(float64(origRank[out] - r0))
	if out != baseline {
		st.Changed++
		if pick == 0 {
			st.ChangedFirst++
		} else {
			st.ChangedLater++
		}
	}
	if opts[out][FeatNoop] != 0 {
		st.HoldViolations++
		return baseline
	}
	scores := make([]float64, len(opts))
	for i, v := range sc {
		scores[i] = v
	}
	r.sample(opts, pick, baseline, out, scores)
	return out
}

func (r *AttackRanker) sample(opts [][]float64, pick, baseline, out int, scores []float64) {
	if len(r.Stats.Samples) >= maxRankSamples || len(r.P) != len(opts) {
		return
	}
	hold := -1
	for i, x := range opts {
		if x[FeatNoop] != 0 {
			hold = i
		}
	}
	r.Stats.Samples = append(r.Stats.Samples, RankSample{Pick: pick, Options: len(opts), Hold: hold, Baseline: baseline,
		Launched: out, P: append([]float64(nil), r.P...), Scores: scores})
}
