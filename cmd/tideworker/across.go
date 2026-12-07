package main

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"tidebound/arena"
)

// Across-seed summary (critic experiment, docs/CRITIC.md): each training seed
// is one paired sample of a training method, weighted equally whatever its
// benchmark games or decisions. Benchmark intervals (pairs of maps) describe
// one trained network each; they say nothing about another training run, so
// they are not pooled into an interval for the method.

// expContrast is treatment minus control against one opponent, in one seed,
// with an approximate 95% interval (the two benchmarks treated as
// independent; they share maps, so it is conservative).
type expContrast struct {
	ShareDiff float64 `json:"share_diff"`
	ShareLo   float64 `json:"share_lo"`
	ShareHi   float64 `json:"share_hi"`
	PlaceDiff float64 `json:"place_diff"`
	PlaceLo   float64 `json:"place_lo"`
	PlaceHi   float64 `json:"place_hi"`
}

func contrast(t, c arena.BenchResult) expContrast {
	diff := func(a, alo, ahi, b, blo, bhi float64) (float64, float64, float64) {
		sa, sb := (ahi-alo)/(2*1.96), (bhi-blo)/(2*1.96)
		se := math.Sqrt(sa*sa + sb*sb)
		return a - b, a - b - 1.96*se, a - b + 1.96*se
	}
	var x expContrast
	x.ShareDiff, x.ShareLo, x.ShareHi = diff(t.Share, t.ShareLo, t.ShareHi, c.Share, c.ShareLo, c.ShareHi)
	x.PlaceDiff, x.PlaceLo, x.PlaceHi = diff(t.Diff, t.DiffLo, t.DiffHi, c.Diff, c.DiffLo, c.DiffHi)
	return x
}

// expSeedResult is one training seed's paired result, oriented to the
// treatment.
type expSeedResult struct {
	Seed      int     `json:"seed"`
	Share     float64 `json:"share"` // treatment's head-to-head win share at equal games
	ShareLo   float64 `json:"share_lo"`
	ShareHi   float64 `json:"share_hi"`
	Diff      float64 `json:"place_diff"`
	DiffLo    float64 `json:"diff_lo"`
	DiffHi    float64 `json:"diff_hi"`
	TimeBasis string  `json:"time_basis"` // "equal wall time", or "equal games" when no earlier snapshot differed
	TimeShare float64 `json:"time_share"`
	TimeDiff  float64 `json:"time_place_diff"`
	// the held-out panel: treatment minus control against each anchor, and
	// their equal-weight means
	Anchors    map[string]expContrast `json:"anchors"`
	PanelShare float64                `json:"panel_share_diff"`
	PanelPlace float64                `json:"panel_place_diff"`
	// the champion comparison (each arm against the experiment start),
	// separate from adoption
	TreatVsStart   arena.BenchResult `json:"treatment_vs_start"`
	ControlVsStart arena.BenchResult `json:"control_vs_start"`
	TreatHours     float64           `json:"treatment_hours"`
	ControlHours   float64           `json:"control_hours"`
}

// expStat describes one measure across seeds. TLo/THi is a paired t interval
// (df = seeds − 1): with three seeds it is very imprecise, descriptive only.
type expStat struct {
	N    int     `json:"seeds"`
	Mean float64 `json:"mean"`
	SD   float64 `json:"sd"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	TLo  float64 `json:"t_lo,omitempty"`
	THi  float64 `json:"t_hi,omitempty"`
}

// tCrit is the two-sided 95% t quantile for df degrees of freedom.
func tCrit(df int) float64 {
	tab := []float64{0, 12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228}
	if df < len(tab) {
		return tab[df]
	}
	return 1.96
}

func describe(xs []float64) expStat {
	st := expStat{N: len(xs)}
	if len(xs) == 0 {
		return st
	}
	st.Min, st.Max = xs[0], xs[0]
	for _, x := range xs {
		st.Mean += x / float64(len(xs))
		st.Min, st.Max = math.Min(st.Min, x), math.Max(st.Max, x)
	}
	if len(xs) > 1 {
		v := 0.0
		for _, x := range xs {
			v += (x - st.Mean) * (x - st.Mean)
		}
		st.SD = math.Sqrt(v / float64(len(xs)-1))
		h := tCrit(len(xs)-1) * st.SD / math.Sqrt(float64(len(xs)))
		st.TLo, st.THi = st.Mean-h, st.Mean+h
	}
	return st
}

// expAcross is the across-seed summary and predeclared screen of one
// treatment against the control.
type expAcross struct {
	Treatment  string          `json:"treatment"`
	Control    string          `json:"control"`
	Seeds      []expSeedResult `json:"seeds"`
	Share      expStat         `json:"share"`
	Diff       expStat         `json:"place_diff"`
	TimeShare  expStat         `json:"time_share"`
	TimeDiff   expStat         `json:"time_place_diff"`
	PanelShare expStat         `json:"panel_share_diff"`
	PanelPlace expStat         `json:"panel_place_diff"`
	TreatStart expStat         `json:"treatment_vs_start_share"`
	CtrlStart  expStat         `json:"control_vs_start_share"`
	Favouring  int             `json:"seeds_favouring_treatment"` // share > 50% and place > 0
	// anchors with a clearly negative place contrast (interval below 0) in
	// two or more seeds
	RepeatedHarm    []string        `json:"repeated_anchor_harm,omitempty"`
	FailedTreatment []string        `json:"failed_treatment_arms,omitempty"`
	FailedControl   []string        `json:"failed_control_arms,omitempty"`
	Checks          map[string]bool `json:"checks"`
	Verdict         string          `json:"verdict"`
}

// acrossRuleFor is the frozen rule text; allArms: rule 5 covers control arms
// too (the capacity experiment on), not only treatment arms (the critic
// experiment).
func acrossRuleFor(allArms bool) string {
	if allArms {
		return strings.Replace(acrossRule, "(5) every treatment arm completed (no guard stop or failure)",
			"(5) every treatment and control arm completed (no guard stop or failure)", 1)
	}
	return acrossRule
}

const acrossRule = "Three-seed screen (docs/CRITIC.md, docs/CAPACITY.md; frozen before training): pass only if all hold: " +
	"(1) mean equal-games head-to-head share >= 52% and mean place difference > 0; " +
	"(2) a majority of seeds (2 of 3) favour the treatment on both share (> 50%) and place (> 0); " +
	"(3) mean equal-wall-time share > 50% and mean place difference > 0; " +
	"(4) held-out panel: mean place contrast >= -0.01 and mean share contrast >= -1 point; " +
	"(5) every treatment arm completed (no guard stop or failure). " +
	"An anchor with a clearly negative place contrast in >= 2 seeds holds a pass for review. " +
	"Seeds are weighted equally; map-pair intervals are not pooled across seeds. A pass leads to confirmation on >= 2 more seeds, not adoption."

// summariseAcross applies the three-seed screen to per-seed results.
// allArms makes a failed control arm fail rule 5 too.
func summariseAcross(treatment, control string, seeds []expSeedResult, failedT, failedC []string, allArms bool) expAcross {
	x := expAcross{Treatment: treatment, Control: control, Seeds: seeds, FailedTreatment: failedT, FailedControl: failedC,
		Checks: map[string]bool{}}
	var sh, d, ts, td, ps, pp, tst, cst []float64
	harm := map[string]int{}
	for _, s := range seeds {
		sh, d, ts, td = append(sh, s.Share), append(d, s.Diff), append(ts, s.TimeShare), append(td, s.TimeDiff)
		ps, pp = append(ps, s.PanelShare), append(pp, s.PanelPlace)
		tst, cst = append(tst, s.TreatVsStart.Share), append(cst, s.ControlVsStart.Share)
		if s.Share > 0.5 && s.Diff > 0 {
			x.Favouring++
		}
		for a, c := range s.Anchors {
			if c.PlaceHi < 0 {
				harm[a]++
			}
		}
	}
	for a, n := range harm {
		if n >= 2 {
			x.RepeatedHarm = append(x.RepeatedHarm, a)
		}
	}
	sort.Strings(x.RepeatedHarm)
	x.Share, x.Diff, x.TimeShare, x.TimeDiff = describe(sh), describe(d), describe(ts), describe(td)
	x.PanelShare, x.PanelPlace, x.TreatStart, x.CtrlStart = describe(ps), describe(pp), describe(tst), describe(cst)
	x.Checks["1 equal games: mean share >= 52%, mean place > 0"] = x.Share.Mean >= 0.52 && x.Diff.Mean > 0
	x.Checks["2 majority of seeds favour on both"] = 2*x.Favouring > len(seeds)
	x.Checks["3 equal wall time: mean share > 50%, mean place > 0"] = x.TimeShare.Mean > 0.5 && x.TimeDiff.Mean > 0
	x.Checks["4 held-out panel: mean place >= -0.01, mean share >= -1 point"] = x.PanelPlace.Mean >= -0.01 && x.PanelShare.Mean >= -0.01
	if allArms {
		x.Checks["5 every treatment and control arm completed"] = len(failedT) == 0 && len(failedC) == 0
	} else {
		x.Checks["5 every treatment arm completed"] = len(failedT) == 0
	}
	pass := true
	var failed []string
	for _, k := range sortedChecks(x.Checks) {
		if !x.Checks[k] {
			pass = false
			failed = append(failed, k[:1])
		}
	}
	switch {
	case len(failedC) > 0 && !allArms:
		x.Verdict = "incomplete: a control arm failed (" + strings.Join(failedC, ", ") + "); rerun that seed after fixing the cause"
	case len(seeds) == 0:
		x.Verdict = "incomplete: no seed has both arms"
	case !pass:
		x.Verdict = "fail (rules " + strings.Join(failed, ", ") + "): keep the control (" + control + ")"
	case len(x.RepeatedHarm) > 0:
		x.Verdict = "pass held for review: repeated clear harm against " + strings.Join(x.RepeatedHarm, ", ")
	default:
		x.Verdict = "pass the screen: confirm with at least two more paired training seeds (not adoption; not checkpoint promotion)"
	}
	if len(seeds) < 3 {
		x.Verdict += fmt.Sprintf(" [only %d seed(s)]", len(seeds))
	}
	return x
}

func sortedChecks(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
