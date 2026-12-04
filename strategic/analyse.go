package strategic

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
)

// Records are a pilot's records, as read back.
type Records struct {
	Header Header
	States []*State
	Runs   []Run
}

// Read reads a pilot's JSONL records.
func Read(path string) (*Records, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rec := &Records{}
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
			return nil, fmt.Errorf("%s:%d: %v", path, line, err)
		}
		switch k.Kind {
		case "header":
			err = json.Unmarshal(b, &rec.Header)
			if err == nil && rec.Header.Schema != Schema {
				err = fmt.Errorf("schema %d, this build reads %d", rec.Header.Schema, Schema)
			}
		case "state":
			var s State
			err = json.Unmarshal(b, &s)
			rec.States = append(rec.States, &s)
		case "run":
			var r Run
			err = json.Unmarshal(b, &r)
			rec.Runs = append(rec.Runs, r)
		default:
			err = fmt.Errorf("unknown kind %q", k.Kind)
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, line, err)
		}
	}
	return rec, sc.Err()
}

// Analysis is the pilot's result.
type Analysis struct {
	Schema    int    `json:"schema_version"`
	Networks  string `json:"networks"`
	NetHash   string `json:"networks_hash"`
	Revision  string `json:"code_revision"`
	Reps      int    `json:"reps"`
	Discovery int    `json:"discovery_reps"`
	Boot      int    `json:"bootstrap"`
	// counts
	StatesSampled  int `json:"states_sampled"`
	StatesNoopFail int `json:"states_failing_replay"`
	StatesUsed     int `json:"states_used"`
	SourceGames    int `json:"source_games"`
	Candidates     int `json:"candidates"`
	Runs           int `json:"continuations"`
	Invalid        int `json:"invalid_continuations"` // forced decision not reached or mismatched
	Refused        int `json:"forced_attacks_refused"`
	Unique         int `json:"unique_trajectories"`
	Fallbacks      int `json:"selection_fallbacks"`
	Excluded       int `json:"options_not_played"`
	OptionsTotal   int `json:"options_offered"`
	// primary: the selected alternative's held-out uplift over the baseline
	Primary []Uplift `json:"held_out_uplift"` // all, then per stratum
	// prespecified comparisons on all reps (no selection)
	Prespecified []Uplift `json:"prespecified"`
	// exploratory: the discovery maxima (biased upwards)
	Exploratory []Uplift `json:"exploratory_discovery_max"`
	// per state
	PerState []StateResult `json:"per_state"`
}

// Uplift is a mean paired difference (alternative − baseline) over states,
// with an interval from resampling source games.
type Uplift struct {
	Name      string     `json:"name"`
	States    int        `json:"states"`
	Reward    float64    `json:"reward"`
	RewardCI  [2]float64 `json:"reward_ci95"`
	Win       float64    `json:"win"`
	WinCI     [2]float64 `json:"win_ci95"`
	Positive  float64    `json:"share_positive"` // states whose difference is above 0
	Clear     float64    `json:"share_clear"`    // states whose own interval (t, over reps) is above 0
	ClearNeg  float64    `json:"share_clear_negative"`
	OreDiff   float64    `json:"ore"`
	BetrayDif float64    `json:"betrayals"`
	AtkDiff   float64    `json:"attacks"`
}

// StateResult is one state's numbers.
type StateResult struct {
	ID         string    `json:"id"`
	Stratum    string    `json:"stratum"`
	Phase      string    `json:"phase"`
	BaseHold   bool      `json:"baseline_hold"`
	BaseReward float64   `json:"baseline_reward"` // mean over all reps
	Selected   int       `json:"selected"`        // option chosen on discovery reps (-1 none)
	SelReason  string    `json:"selected_reason"`
	DiscDiff   float64   `json:"discovery_diff"`
	HeldOut    float64   `json:"held_out_diff"`
	HeldOutWin float64   `json:"held_out_win_diff"`
	Diffs      []OptDiff `json:"options"` // every alternative, all reps (exploratory)
}

// OptDiff is one alternative's mean paired difference over all reps.
type OptDiff struct {
	Option int     `json:"option"`
	Reason string  `json:"reason"`
	Class  string  `json:"class"`
	Reward float64 `json:"reward"`
	SE     float64 `json:"se"`
	N      int     `json:"reps"`
}

type cell struct {
	ok  map[int]bool
	out map[int]Run
}

// paired returns per-rep differences (alternative − baseline) over the reps
// in use where both continuations are valid.
func paired(base, alt cell, use func(int) bool, f func(Run) float64) []float64 {
	var reps []int
	for r := range alt.out {
		reps = append(reps, r)
	}
	sort.Ints(reps)
	var d []float64
	for _, r := range reps {
		if use(r) && alt.ok[r] && base.ok[r] {
			d = append(d, f(alt.out[r])-f(base.out[r]))
		}
	}
	return d
}

func mean(x []float64) float64 {
	if len(x) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}

func se(x []float64) float64 {
	if len(x) < 2 {
		return math.NaN()
	}
	m, s := mean(x), 0.0
	for _, v := range x {
		s += (v - m) * (v - m)
	}
	return math.Sqrt(s / float64(len(x)-1) / float64(len(x)))
}

// tcrit is the two-sided 95% t quantile for n−1 degrees of freedom.
func tcrit(n int) float64 {
	t := []float64{0, 12.71, 4.30, 3.18, 2.78, 2.57, 2.45, 2.36, 2.31, 2.26, 2.23, 2.20, 2.18, 2.16, 2.14, 2.13}
	if df := n - 1; df >= 1 && df < len(t) {
		return t[df]
	}
	return 1.96 + 2.4/float64(max(1, n-1))
}

type stateVal struct {
	src            int
	reward, win    float64
	ore, bet, atk  float64
	clear, clearNg bool
}

func summarise(name string, v []stateVal, boot int, seed int64) Uplift {
	u := Uplift{Name: name, States: len(v)}
	if len(v) == 0 {
		return u
	}
	// cluster by source game
	by := map[int][]int{}
	var keys []int
	for i, s := range v {
		if by[s.src] == nil {
			keys = append(keys, s.src)
		}
		by[s.src] = append(by[s.src], i)
	}
	sort.Ints(keys)
	stat := func(pick []int, f func(stateVal) float64) float64 {
		s, n := 0.0, 0.0
		for _, k := range pick {
			for _, i := range by[k] {
				s, n = s+f(v[i]), n+1
			}
		}
		return s / n
	}
	ci := func(f func(stateVal) float64) (float64, [2]float64) {
		m := stat(keys, f)
		rng := rand.New(rand.NewSource(seed))
		st := make([]float64, boot)
		pick := make([]int, len(keys))
		for b := range st {
			for j := range pick {
				pick[j] = keys[rng.Intn(len(keys))]
			}
			st[b] = stat(pick, f)
		}
		sort.Float64s(st)
		return m, [2]float64{st[int(0.025*float64(boot))], st[min(boot-1, int(0.975*float64(boot)))]}
	}
	u.Reward, u.RewardCI = ci(func(s stateVal) float64 { return s.reward })
	u.Win, u.WinCI = ci(func(s stateVal) float64 { return s.win })
	pos, clr, cln := 0.0, 0.0, 0.0
	for _, s := range v {
		if s.reward > 0 {
			pos++
		}
		if s.clear {
			clr++
		}
		if s.clearNg {
			cln++
		}
		u.OreDiff += s.ore / float64(len(v))
		u.BetrayDif += s.bet / float64(len(v))
		u.AtkDiff += s.atk / float64(len(v))
	}
	n := float64(len(v))
	u.Positive, u.Clear, u.ClearNeg = pos/n, clr/n, cln/n
	return u
}

// Analyse computes the pilot's result: for every state, the alternative with
// the best mean paired reward difference on the discovery reps is selected
// (ties: candidate order), and its difference is measured on the other reps
// only (held out). Comparisons fixed in advance (hold where the baseline
// attacked; the most likely attack where it held) use all reps.
func Analyse(rec *Records, boot int, seed int64) *Analysis {
	if boot <= 0 {
		boot = 2000
	}
	h := rec.Header
	a := &Analysis{Schema: Schema, Networks: h.Networks, NetHash: h.NetworksHash, Revision: h.Revision, Reps: h.Reps, Discovery: h.Discovery, Boot: boot}
	disc := func(r int) bool { return r < h.Discovery }
	conf := func(r int) bool { return r >= h.Discovery }
	all := func(int) bool { return true }
	cells := map[string]map[int]*cell{}
	ends := map[string]bool{}
	for _, r := range rec.Runs {
		a.Runs++
		valid := r.Out.Fired && r.Out.Mismatch == ""
		if !valid {
			a.Invalid++
		}
		if r.Out.Launched == 0 {
			a.Refused++
		}
		ends[fmt.Sprintf("%s/%d/%s", r.State, r.Option, r.Out.EndHash)] = true
		if cells[r.State] == nil {
			cells[r.State] = map[int]*cell{}
		}
		c := cells[r.State][r.Option]
		if c == nil {
			c = &cell{ok: map[int]bool{}, out: map[int]Run{}}
			cells[r.State][r.Option] = c
		}
		c.ok[r.Rep], c.out[r.Rep] = valid, r
	}
	a.Unique = len(ends)
	reward := func(r Run) float64 { return r.Out.Reward }
	win := func(r Run) float64 { return b2f(r.Out.Win) }
	ore := func(r Run) float64 { return r.Out.Ore }
	bet := func(r Run) float64 { return float64(r.Out.Betrayals) }
	atk := func(r Run) float64 { return float64(r.Out.Attacks) }
	srcs := map[int]bool{}
	var prim, expl []stateVal
	strat := map[string][]stateVal{}
	var holdAlt, attackAlt []stateVal
	for _, st := range rec.States {
		a.StatesSampled++
		a.OptionsTotal += len(st.Options)
		a.Excluded += st.Excluded
		if st.Fallback != "" {
			a.Fallbacks++
		}
		if !st.NoopOK {
			a.StatesNoopFail++
			continue
		}
		cs := cells[st.ID]
		base := cs[st.Baseline]
		if base == nil {
			continue
		}
		a.StatesUsed++
		a.Candidates += len(st.Candidates)
		srcs[st.Source] = true
		sr := StateResult{ID: st.ID, Stratum: st.Stratum, Phase: st.Phase, BaseHold: st.BaseHold, Selected: -1}
		var bv []float64
		for r, ok := range base.ok {
			if ok {
				bv = append(bv, base.out[r].Out.Reward)
			}
		}
		sr.BaseReward = mean(bv)
		bestD := math.Inf(-1)
		var sel *Candidate
		for i := range st.Candidates {
			c := &st.Candidates[i]
			if c.Option == st.Baseline || cs[c.Option] == nil {
				continue
			}
			d := paired(*base, *cs[c.Option], all, reward)
			sr.Diffs = append(sr.Diffs, OptDiff{Option: c.Option, Reason: c.Reason, Class: c.Class, Reward: mean(d), SE: se(d), N: len(d)})
			dd := paired(*base, *cs[c.Option], disc, reward)
			if len(dd) > 0 && mean(dd) > bestD {
				bestD, sel = mean(dd), c
			}
		}
		val := func(c *Candidate, use func(int) bool) stateVal {
			alt := *cs[c.Option]
			d := paired(*base, alt, use, reward)
			m, e := mean(d), se(d)
			t := tcrit(len(d))
			return stateVal{src: st.Source, reward: m, win: mean(paired(*base, alt, use, win)), ore: mean(paired(*base, alt, use, ore)),
				bet: mean(paired(*base, alt, use, bet)), atk: mean(paired(*base, alt, use, atk)),
				clear: !math.IsNaN(e) && m-t*e > 0, clearNg: !math.IsNaN(e) && m+t*e < 0}
		}
		if sel != nil {
			hv := val(sel, conf)
			if !math.IsNaN(hv.reward) {
				sr.Selected, sr.SelReason, sr.DiscDiff, sr.HeldOut, sr.HeldOutWin = sel.Option, sel.Reason, bestD, hv.reward, hv.win
				prim = append(prim, hv)
				strat[st.Stratum] = append(strat[st.Stratum], hv)
				expl = append(expl, stateVal{src: st.Source, reward: bestD, win: mean(paired(*base, *cs[sel.Option], disc, win))})
			}
		}
		// prespecified, all reps
		for i := range st.Candidates {
			c := &st.Candidates[i]
			if c.Option == st.Baseline || cs[c.Option] == nil {
				continue
			}
			if !st.BaseHold && c.Reason == "hold" {
				holdAlt = append(holdAlt, val(c, all))
			}
			if st.BaseHold && c.Reason == "top_p" {
				attackAlt = append(attackAlt, val(c, all))
				break // the first top_p only
			}
		}
		a.PerState = append(a.PerState, sr)
	}
	a.SourceGames = len(srcs)
	a.Primary = append(a.Primary, summarise("all states", prim, boot, seed))
	for _, s := range Strata {
		a.Primary = append(a.Primary, summarise("stratum "+s, strat[s], boot, seed))
	}
	a.Prespecified = []Uplift{
		summarise("hold instead of the network's attack", holdAlt, boot, seed),
		summarise("most likely attack instead of the network's hold", attackAlt, boot, seed),
	}
	a.Exploratory = []Uplift{summarise("best alternative on discovery reps (in-sample, biased upwards)", expl, boot, seed)}
	return a
}

func b2f(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

// Text renders the analysis.
func (a *Analysis) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "continuation-value pilot — %s (networks %s, code %.12s); %d reps (%d discovery, %d confirmation); %d source-game resamples\n",
		a.Networks, a.NetHash, a.Revision, a.Reps, a.Discovery, a.Reps-a.Discovery, a.Boot)
	fmt.Fprintf(&b, "states: %d sampled, %d failed the replay check, %d used, from %d source games (%d selection fallbacks)\n",
		a.StatesSampled, a.StatesNoopFail, a.StatesUsed, a.SourceGames, a.Fallbacks)
	fmt.Fprintf(&b, "options: %d offered, %d played as candidates, %d not played; continuations %d (%d invalid), forced attacks refused %d, unique trajectories %d\n",
		a.OptionsTotal, a.Candidates, a.Excluded, a.Runs, a.Invalid, a.Refused, a.Unique)
	row := func(u Uplift) {
		fmt.Fprintf(&b, "  %-52s %4d  %+.3f [%+.3f, %+.3f]  %+.3f [%+.3f, %+.3f]  %4.0f%%  %4.0f%%  %4.0f%%  %+6.1f  %+5.2f  %+5.1f\n",
			u.Name, u.States, u.Reward, u.RewardCI[0], u.RewardCI[1], u.Win, u.WinCI[0], u.WinCI[1], 100*u.Positive, 100*u.Clear, 100*u.ClearNeg, u.OreDiff, u.BetrayDif, u.AtkDiff)
	}
	head := "  %-52s %4s  %-24s  %-24s  %5s  %5s  %5s  %6s  %5s  %5s\n"
	fmt.Fprintf(&b, "\nPRIMARY: selected alternative minus baseline, held-out reps only\n"+head, "", "n", "place reward", "win", ">0", "clear+", "clear-", "ore", "betr", "atk")
	for _, u := range a.Primary {
		row(u)
	}
	fmt.Fprintf(&b, "\nPRESPECIFIED (all reps, no selection)\n"+head, "", "n", "place reward", "win", ">0", "clear+", "clear-", "ore", "betr", "atk")
	for _, u := range a.Prespecified {
		row(u)
	}
	fmt.Fprintf(&b, "\nEXPLORATORY (in-sample maxima; do not read as regret)\n"+head, "", "n", "place reward", "win", ">0", "clear+", "clear-", "ore", "betr", "atk")
	for _, u := range a.Exploratory {
		row(u)
	}
	return b.String()
}
