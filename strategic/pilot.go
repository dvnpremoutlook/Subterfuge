// Package strategic runs the continuation-value pilot (read-only): at
// attack decisions sampled from ordinary self-play it forces each of a few
// options once, plays every branch to the normal end with all agents active,
// and compares finishing-place rewards against the network's own choice.
// It changes no network, feature, reward or rule, and nothing in training.
package strategic

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand"
	"sort"
	"sync"
	"time"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/policy"
)

// Schema versions the pilot's records.
const Schema = 1

// Options configure a pilot run.
type Options struct {
	States   int   // decision states, one per independent source game
	MaxOpts  int   // options per state, baseline and hold included (default 6)
	Reps     int   // continuations per option (default 16; the first half discovers, the rest confirm)
	Seed     int64 // source games, selection and replicate seeds
	Parallel int
	MaxRuns  int // refuse to start more continuations than this (default 9600)
	// Strict stops before any continuation if a forced no-op doesn't
	// reproduce its source game.
	Strict bool
}

func (o *Options) defaults() {
	if o.MaxOpts <= 0 {
		o.MaxOpts = 6
	}
	if o.Reps <= 0 {
		o.Reps = 16
	}
	if o.Seed == 0 {
		o.Seed = 1
	}
	if o.Parallel <= 0 {
		o.Parallel = 1
	}
	if o.MaxRuns <= 0 {
		o.MaxRuns = 9600
	}
}

// Header is the first record.
type Header struct {
	Kind         string    `json:"kind"` // header
	Schema       int       `json:"schema_version"`
	Networks     string    `json:"networks"`
	NetworksHash string    `json:"networks_hash"`
	Revision     string    `json:"code_revision"`
	MaxHours     float64   `json:"max_hours"`
	States       int       `json:"states"`
	MaxOpts      int       `json:"max_options"`
	Reps         int       `json:"reps"`
	Discovery    int       `json:"discovery_reps"` // reps 0..Discovery-1 choose, the rest confirm
	Seed         int64     `json:"seed"`
	Mode         string    `json:"mode"`
	Selection    string    `json:"selection"`
	Candidates   string    `json:"candidates"`
	Reward       []float64 `json:"reward_table"`
	FeatureNames []string  `json:"feature_names"`
	Started      string    `json:"started"`
}

// Candidate is one option of a state the pilot plays.
type Candidate struct {
	Option int     `json:"option"`
	Reason string  `json:"reason"` // baseline | hold | top_p | reserve | package | random
	Class  string  `json:"class"`
	P      float64 `json:"p"`
}

// State is one sampled decision.
type State struct {
	Kind        string      `json:"kind"` // state
	ID          string      `json:"id"`
	Source      int         `json:"source"` // index of the source game
	GameSeed    int64       `json:"game_seed"`
	Actor       int         `json:"actor"`
	Agent       string      `json:"agent"`
	At          int         `json:"at"` // the actor's attack decision number
	Pick        int         `json:"pick"`
	Hour        float64     `json:"hour"`
	Phase       string      `json:"phase"`   // early | mid | late
	Stratum     string      `json:"stratum"` // the stratum this game was assigned
	Fallback    string      `json:"fallback,omitempty"`
	Eligible    int         `json:"eligible_decisions"` // in the assigned stratum and phase
	BaseHold    bool        `json:"baseline_hold"`
	ReserveOpt  bool        `json:"reserve_offered"`
	PackageOpt  bool        `json:"package_offered"`
	Baseline    int         `json:"baseline"`
	Options     [][]float64 `json:"options"`
	Classes     []string    `json:"classes"`
	P           []float64   `json:"p"`
	Hash        string      `json:"options_hash"`
	Candidates  []Candidate `json:"candidates"`
	Excluded    int         `json:"excluded_options"`
	SourceRew   float64     `json:"source_reward"`
	SourceEnd   string      `json:"source_end_hash"`
	NoopOK      bool        `json:"noop_reproduces"`
	NoopEnd     string      `json:"noop_end_hash"`
	NoopMessage string      `json:"noop_message,omitempty"`
}

// Run is one continuation's record.
type Run struct {
	Kind    string          `json:"kind"` // run
	State   string          `json:"state"`
	Source  int             `json:"source"`
	Option  int             `json:"option"`
	Rep     int             `json:"rep"`
	RepSeed int64           `json:"rep_seed"`
	Out     arena.CVOutcome `json:"outcome"`
	Seconds float64         `json:"seconds"`
}

// Strata, assigned to source games in turn.
var Strata = []string{"hold", "attack", "package", "reserve"}

// Phases, assigned to source games in turn (every fourth game moves on).
var Phases = []string{"early", "mid", "late"}

// ClassOf names an option's class from its features.
func ClassOf(x []float64) string {
	switch {
	case x[policy.FeatNoop] != 0:
		return "hold"
	case x[policy.FeatReserve] > 0 && x[policy.FeatPackage] > 0:
		return "reserve_package"
	case x[policy.FeatReserve] > 0:
		return "reserve_crew"
	case x[policy.FeatPackage] > 0:
		return "package"
	}
	return "crew"
}

func phaseOf(h, maxH float64) string {
	switch {
	case h < maxH/3:
		return "early"
	case h < 2*maxH/3:
		return "mid"
	}
	return "late"
}

func seedOf(parts ...int64) int64 {
	h := fnv.New64a()
	for _, p := range parts {
		fmt.Fprintf(h, "%d/", p)
	}
	return int64(h.Sum64() >> 1)
}

// GameSeed is source game i's seed.
func GameSeed(seed int64, i int) int64 { return seedOf(seed, 0x5011ce, int64(i)) }

// RepSeed is replicate r's seed at source game i: the same for every option
// there (matched continuations).
func RepSeed(seed int64, i, r int) int64 { return seedOf(seed, 0x4e9, int64(i), int64(r)) }

type decision struct {
	seat int
	d    policy.ForceDecision
}

func inStratum(s string, d policy.ForceDecision) bool {
	hold := d.Options[d.Baseline][policy.FeatNoop] != 0
	switch s {
	case "hold":
		return hold
	case "attack":
		return !hold
	case "package", "reserve":
		for _, x := range d.Options {
			if c := ClassOf(x); (s == "package" && (c == "package" || c == "reserve_package")) ||
				(s == "reserve" && (c == "reserve_crew" || c == "reserve_package")) {
				return true
			}
		}
	}
	return false
}

// SelectState picks source game i's decision by the fixed rule: stratum
// Strata[i mod 4], phase Phases[(i/4) mod 3], uniformly among the game's
// decisions (any seat) in both; failing that, the stratum in any phase;
// failing that, any decision. Outcomes are never looked at.
func SelectState(i int, seed int64, decs []decision, maxH float64) (decision, string, string, int, bool) {
	stratum, phase := Strata[i%len(Strata)], Phases[(i/len(Strata))%len(Phases)]
	rng := rand.New(rand.NewSource(seedOf(seed, 0x5e1ec7, int64(i))))
	var usable []decision
	for _, d := range decs {
		if len(d.d.Options) >= 2 && len(d.d.P) == len(d.d.Options) {
			usable = append(usable, d)
		}
	}
	for level, keep := range []func(decision) bool{
		func(d decision) bool { return inStratum(stratum, d.d) && phaseOf(d.d.Hour, maxH) == phase },
		func(d decision) bool { return inStratum(stratum, d.d) },
		func(decision) bool { return true },
	} {
		var c []decision
		for _, d := range usable {
			if keep(d) {
				c = append(c, d)
			}
		}
		if len(c) > 0 {
			fb := ""
			if level == 1 {
				fb = "no decision in " + stratum + "/" + phase + ": any phase"
			} else if level == 2 {
				fb = "no decision in " + stratum + ": any decision"
			}
			return c[rng.Intn(len(c))], stratum, fb, len(c), true
		}
	}
	return decision{}, stratum, "", 0, false
}

// ChooseCandidates picks up to max options by the fixed rule: the baseline,
// hold, the most likely other option, the most likely reserve option, the
// most likely package option, one seeded random option, then more by
// probability and at random. Outcomes are never looked at.
func ChooseCandidates(d policy.ForceDecision, max int, seed int64) []Candidate {
	n := len(d.Options)
	taken := map[int]bool{}
	var out []Candidate
	add := func(i int, why string) {
		if i >= 0 && i < n && !taken[i] && len(out) < max {
			taken[i] = true
			out = append(out, Candidate{Option: i, Reason: why, Class: ClassOf(d.Options[i]), P: d.P[i]})
		}
	}
	byP := make([]int, n)
	for i := range byP {
		byP[i] = i
	}
	sort.SliceStable(byP, func(a, b int) bool { return d.P[byP[a]] > d.P[byP[b]] })
	best := func(ok func(int) bool) int {
		for _, i := range byP {
			if !taken[i] && ok(i) {
				return i
			}
		}
		return -1
	}
	hold := -1
	for i, x := range d.Options {
		if x[policy.FeatNoop] != 0 {
			hold = i
		}
	}
	rng := rand.New(rand.NewSource(seed))
	random := func() int {
		var left []int
		for i := 0; i < n; i++ {
			if !taken[i] {
				left = append(left, i)
			}
		}
		if len(left) == 0 {
			return -1
		}
		return left[rng.Intn(len(left))]
	}
	add(d.Baseline, "baseline")
	add(hold, "hold")
	add(best(func(int) bool { return true }), "top_p")
	add(best(func(i int) bool { c := ClassOf(d.Options[i]); return c == "reserve_crew" || c == "reserve_package" }), "reserve")
	add(best(func(i int) bool { c := ClassOf(d.Options[i]); return c == "package" || c == "reserve_package" }), "package")
	add(random(), "random")
	for len(out) < max && len(out) < n {
		add(best(func(int) bool { return true }), "top_p")
		add(random(), "random")
	}
	return out
}

// Pilot runs the pilot and writes its records to w.
func Pilot(l arena.Lineup, label string, cfg *engine.Config, opt Options, w io.Writer, logf func(string, ...any)) error {
	opt.defaults()
	if opt.States <= 0 {
		return fmt.Errorf("no states asked")
	}
	if n := opt.States * opt.MaxOpts * opt.Reps; n > opt.MaxRuns {
		return fmt.Errorf("%d states × %d options × %d reps = %d continuations, above the cap of %d", opt.States, opt.MaxOpts, opt.Reps, n, opt.MaxRuns)
	}
	bw := bufio.NewWriter(w)
	defer bw.Flush()
	enc := json.NewEncoder(bw)
	start := time.Now()
	h := Header{Kind: "header", Schema: Schema, Networks: label, NetworksHash: l.Hash(), Revision: arena.BuildRevision(),
		MaxHours: cfg.MaxHours, States: opt.States, MaxOpts: opt.MaxOpts, Reps: opt.Reps, Discovery: opt.Reps / 2, Seed: opt.Seed,
		Mode: "source games: ordinary self-play, every seat an agent with its networks sampling at temperature 1, no reputations; " +
			"branches replay the source game from the start (same seeds), force one attack decision once, then every seat's samplers " +
			"and the engine are reseeded with the replicate seed (the same for every option of a state) and all seats play on to the normal end",
		Selection: "source game i: stratum Strata[i mod 4] (hold, attack, package, reserve), phase Phases[(i/4) mod 3] (early, mid, late), " +
			"uniformly among that game's decisions (any seat) in both; else the stratum in any phase; else any decision",
		Candidates: "baseline, hold, most likely other option, most likely reserve option, most likely package option, one seeded random option, " +
			"then by probability and at random, up to max_options",
		Reward: arena.PlaceRewards, FeatureNames: policy.AttackFeatureNames, Started: start.UTC().Format(time.RFC3339)}
	if err := enc.Encode(h); err != nil {
		return err
	}
	// 1. source games and the states sampled from them
	states := make([]*State, opt.States)
	var wg sync.WaitGroup
	jobs := make(chan int)
	for k := 0; k < opt.Parallel; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				seed := GameSeed(opt.Seed, i)
				var decs []decision
				src := arena.PlaySource(l, cfg, seed, func(s int, d policy.ForceDecision) { decs = append(decs, decision{s, d}) })
				d, stratum, fb, elig, ok := SelectState(i, opt.Seed, decs, cfg.MaxHours)
				if !ok {
					continue
				}
				st := &State{Kind: "state", ID: fmt.Sprintf("s%03d", i), Source: i, GameSeed: seed, Actor: d.seat,
					Agent: arena.AgentNames()[d.seat], At: d.d.N, Pick: d.d.Pick, Hour: d.d.Hour, Phase: phaseOf(d.d.Hour, cfg.MaxHours),
					Stratum: stratum, Fallback: fb, Eligible: elig, Baseline: d.d.Baseline, Options: d.d.Options, P: d.d.P, Hash: d.d.Hash,
					SourceRew: src[d.seat].Reward, SourceEnd: src[d.seat].EndHash}
				st.BaseHold = d.d.Options[d.d.Baseline][policy.FeatNoop] != 0
				st.ReserveOpt, st.PackageOpt = inStratum("reserve", d.d), inStratum("package", d.d)
				for _, x := range d.d.Options {
					st.Classes = append(st.Classes, ClassOf(x))
				}
				st.Candidates = ChooseCandidates(d.d, opt.MaxOpts, seedOf(opt.Seed, 0xca4d, int64(i)))
				st.Excluded = len(d.d.Options) - len(st.Candidates)
				// 2. fidelity: the forced no-op must be the source game
				o := arena.PlayBranch(l, cfg, arena.CVBranch{Seed: seed, Actor: d.seat, At: d.d.N, Option: d.d.Baseline, Hash: d.d.Hash, NoReseed: true})
				st.NoopEnd = o.EndHash
				st.NoopOK = o.Fired && o.Mismatch == "" && o.EndHash == st.SourceEnd && o.Reward == st.SourceRew
				if !st.NoopOK {
					st.NoopMessage = fmt.Sprintf("fired %v, mismatch %q, end %s vs source %s", o.Fired, o.Mismatch, o.EndHash, st.SourceEnd)
				}
				states[i] = st
			}
		}()
	}
	for i := 0; i < opt.States; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	bad := 0
	for _, st := range states {
		if st == nil {
			continue
		}
		if !st.NoopOK {
			bad++
		}
		if err := enc.Encode(st); err != nil {
			return err
		}
	}
	logf("%d states sampled in %v; %d forced no-ops failed to reproduce their source game", len(states), time.Since(start).Round(time.Second), bad)
	if bad > 0 && opt.Strict {
		return fmt.Errorf("%d states failed the replay check: branch fidelity not verified, no continuations run", bad)
	}
	// 3. continuations: every candidate × replicate, matched seeds per state
	type job struct {
		st  *State
		opt int
		rep int
	}
	var all []job
	for _, st := range states {
		if st == nil || !st.NoopOK {
			continue
		}
		for _, c := range st.Candidates {
			for r := 0; r < opt.Reps; r++ {
				all = append(all, job{st, c.Option, r})
			}
		}
	}
	out := make(chan Run, 64)
	jc := make(chan job)
	var wg2 sync.WaitGroup
	for k := 0; k < opt.Parallel; k++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			for j := range jc {
				t0 := time.Now()
				rs := RepSeed(opt.Seed, j.st.Source, j.rep)
				o := arena.PlayBranch(l, cfg, arena.CVBranch{Seed: j.st.GameSeed, Actor: j.st.Actor, At: j.st.At, Option: j.opt, Hash: j.st.Hash, RepSeed: rs})
				out <- Run{Kind: "run", State: j.st.ID, Source: j.st.Source, Option: j.opt, Rep: j.rep, RepSeed: rs, Out: o, Seconds: time.Since(t0).Seconds()}
			}
		}()
	}
	go func() {
		for _, j := range all {
			jc <- j
		}
		close(jc)
		wg2.Wait()
		close(out)
	}()
	done, t1 := 0, time.Now()
	var err error
	for r := range out {
		if err == nil {
			err = enc.Encode(r)
		}
		done++
		if done%500 == 0 {
			logf("%d of %d continuations, %.1f per second", done, len(all), float64(done)/time.Since(t1).Seconds())
		}
	}
	logf("%d continuations in %v", done, time.Since(start).Round(time.Second))
	return err
}
