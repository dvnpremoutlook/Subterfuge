package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/pgstore"
)

// arm is one training run of an experiment.
type arm struct {
	label     string
	setting   string
	batch     int
	fixed     []int   // frozen league opponents
	scenario  float64 // share of scenario-start games
	lrMult    float64 // learning-rate multiplier (0: unchanged)
	residual  bool    // residual state critic (critic=residual)
	width     int     // policy heads' hidden width (width=32,64; 0: unchanged)
	widenHash string  // hash of the added units' initial weights (agent-1 tactics)
	cfg       map[string]learner.Config
	seed      int
	end       arena.Lineup
	endV      int
	jobID     int64
	hours     float64 // wall time of the arm's job (training only, from its updates)
	games     int
	stats     *arena.TrainStats
	startW    string
	snaps     []armSnap // networks every ~2% of the run, for equal-time comparisons
	vs        map[string]arena.BenchResult
	failed    error
}

// armSnap is an arm's networks after some of its training.
type armSnap struct {
	elapsed time.Duration
	games   int
	l       arena.Lineup
}

// at is the arm's networks at wall time t: the last snapshot taken by then
// (the end if it finished by then).
func (a *arm) at(t time.Duration) (armSnap, bool) {
	var best armSnap
	ok := false
	for _, s := range a.snaps {
		if s.elapsed <= t {
			best, ok = s, true
		}
	}
	return best, ok
}

// Experiment report (tideworker -exp-out), schema 1.
type expReport struct {
	Schema     int                 `json:"schema_version"`
	Revision   string              `json:"code_revision"`
	Spec       string              `json:"spec"`
	Games      int                 `json:"games_per_arm"`
	Seeds      int                 `json:"seeds"`
	FirstSeed  int                 `json:"first_seed"`
	From       string              `json:"from"`
	StartLabel string              `json:"start_label"`
	StartHash  string              `json:"start_networks"`
	Anchors    []string            `json:"anchors"`
	AnchorInfo []expAnchor         `json:"anchor_roles"`
	Pairs      int                 `json:"bench_pairs"`
	H2HPairs   int                 `json:"head_to_head_pairs"`
	Order      []string            `json:"arm_order"` // the order the arms trained in
	Pool       *arena.ScenarioPool `json:"scenario_pool,omitempty"`
	PoolSecs   float64             `json:"scenario_pool_seconds,omitempty"`
	Arms       []expArm            `json:"arms"`
	HeadToHead []expH2H            `json:"head_to_head"`
	Screening  []expScreen         `json:"screening,omitempty"`
	Across     []expAcross         `json:"across_seeds,omitempty"`
	AcrossRule string              `json:"across_seed_rule,omitempty"`
	Rule       string              `json:"rule"`
}

// expAnchor is one benchmark opponent and its role: the common start, a
// held-out anchor (not a fixed training opponent of any arm), or part of
// the fixed archive (secondary: specialisation, not transfer).
type expAnchor struct {
	Label    string `json:"label"`
	Role     string `json:"role"`
	Networks string `json:"networks"`
}

// expAgg is an equal-weight mean over the held-out anchors, with an
// approximate 95% interval (each benchmark's interval read as ±1.96 SE,
// benchmarks treated as independent).
type expAgg struct {
	Anchors int     `json:"anchors"`
	Share   float64 `json:"share"`
	ShareLo float64 `json:"share_lo"`
	ShareHi float64 `json:"share_hi"`
	Diff    float64 `json:"place_diff"`
	DiffLo  float64 `json:"diff_lo"`
	DiffHi  float64 `json:"diff_hi"`
}

func meanCI(vals, los, his []float64) (m, lo, hi float64) {
	v := 0.0
	for i := range vals {
		m += vals[i] / float64(len(vals))
		se := (his[i] - los[i]) / (2 * 1.96)
		v += se * se
	}
	se := math.Sqrt(v) / float64(len(vals))
	return m, m - 1.96*se, m + 1.96*se
}

type expArm struct {
	Label     string                       `json:"label"`
	Setting   string                       `json:"setting"`
	Seed      int                          `json:"seed"`
	Job       int64                        `json:"job"`
	Failed    string                       `json:"failed,omitempty"`
	EndV      int                          `json:"end_version"`
	EndHash   string                       `json:"end_networks"`
	Hours     float64                      `json:"train_hours"`
	Stats     *arena.TrainStats            `json:"stats"`
	VsAnchors map[string]arena.BenchResult `json:"vs_anchors"`
	HeldOut   *expAgg                      `json:"held_out_aggregate,omitempty"`
	Start     string                       `json:"start_weights"` // checked equal to the experiment start's
	Fixed     []int                        `json:"fixed_versions,omitempty"`
	LRMult    float64                      `json:"lr_multiplier,omitempty"`
	Residual  bool                         `json:"residual_critic,omitempty"`
	// ActorWidth and CriticWidth are the networks' hidden widths at the
	// arm's start (every agent and family checked equal); WidenHash pins the
	// added units' initial weights.
	ActorWidth  int                       `json:"actor_width,omitempty"`
	CriticWidth int                       `json:"critic_width,omitempty"`
	WidenHash   string                    `json:"widen_hash,omitempty"`
	Learner     map[string]learner.Config `json:"learner"` // effective settings per model family
}

type expH2H struct {
	Basis  string            `json:"basis"` // "equal games" or "equal wall time"
	A      string            `json:"a"`
	B      string            `json:"b"`
	AGames int               `json:"a_games"`
	BGames int               `json:"b_games"`
	AHours float64           `json:"a_hours"`
	BHours float64           `json:"b_hours"`
	Result arena.BenchResult `json:"result"`
}

// expScreen is the predeclared screening rule applied to one treatment
// against its control: promote to confirmation only if the treatment wins
// at least 52% of decided games (+2 points) with a positive place
// difference. A screen, not proof of an effect.
type expScreen struct {
	Basis     string  `json:"basis"`
	Treatment string  `json:"treatment"`
	Control   string  `json:"control"`
	Share     float64 `json:"treatment_share"`
	ShareLo   float64 `json:"share_lo"`
	ShareHi   float64 `json:"share_hi"`
	Diff      float64 `json:"place_diff"`
	DiffLo    float64 `json:"diff_lo"`
	DiffHi    float64 `json:"diff_hi"`
	Verdict   string  `json:"verdict"`
	// Degraded lists held-out anchors against which the treatment did
	// clearly worse than the control (win-share difference with its whole
	// approximate 95% interval below 0); any blocks promotion.
	Degraded []string `json:"degraded_vs_held_out,omitempty"`
}

const screenRule = "Screen (equal games): promote the treatment to an independent confirmation only if it wins >= 52% of decided games " +
	"against the control (+2 points) with a positive place difference, and (with held-out anchors) does clearly worse than the control " +
	"against none of them. Adopt only after confirmation on independent seats and " +
	"training seeds with positive intervals and no material regression against anchors. Neutral or worse: stop the treatment. " +
	"A non-significant result is not equivalence."

func screen(basis, t, c string, r arena.BenchResult, tIsA bool) expScreen {
	s := expScreen{Basis: basis, Treatment: t, Control: c, Share: r.Share, ShareLo: r.ShareLo, ShareHi: r.ShareHi,
		Diff: r.Diff, DiffLo: r.DiffLo, DiffHi: r.DiffHi}
	if !tIsA { // the treatment was side B
		s.Share, s.ShareLo, s.ShareHi = 1-r.Share, 1-r.ShareHi, 1-r.ShareLo
		s.Diff, s.DiffLo, s.DiffHi = -r.Diff, -r.DiffHi, -r.DiffLo
	}
	switch {
	case basis != "equal games":
		s.Verdict = "supporting (equal wall time); the screen uses equal games"
	case s.Share >= 0.52 && s.Diff > 0:
		s.Verdict = "promote to confirmation (screening threshold met; not proof)"
	default:
		s.Verdict = "stop the treatment (below the screening threshold)"
	}
	if s.ShareLo < 0.5 && s.ShareHi > 0.5 {
		s.Verdict += "; interval includes 50%"
	}
	return s
}

// runExperiment runs a controlled training experiment (tideworker
// -experiment): every arm trains for the same number of games from the same
// networks (optimizer moments reset, empty league, fresh reputations), with
// one setting changed, then is benchmarked against the experiment's start,
// fixed anchors and the other arms (paired games, 95% intervals), at equal
// games and at equal wall time. Each arm is a normal training job (it shows
// on the Learning page) whose final networks are pinned. Settings:
// "batch=32,96" (games per update), "fixed=none,4295+1500" (frozen
// opponents kept in the league) or "scenario=0,0.1" (share of games that
// start from a replay-verified mid-game position; see arena/scenario.go).
func runExperiment(ctx context.Context, s *pgstore.Store, worker string, nets trainers, spec, from string, games, seeds, firstSeed int,
	anchorList string, sources, h2hPairs int, outPath string) error {
	if firstSeed < 1 {
		return fmt.Errorf("-exp-first-seed %d: want 1 or more", firstSeed)
	}
	key, vals, ok := strings.Cut(spec, "=")
	if !ok || (key != "batch" && key != "fixed" && key != "scenario" && key != "lr_multiplier" && key != "critic" && key != "width") {
		return fmt.Errorf("-experiment %q: want batch=32,96, fixed=none,4295+1500, scenario=0,0.1, lr_multiplier=1,2, critic=base,residual or width=32,64", spec)
	}
	type setting struct {
		name     string
		batch    int
		fixed    []int
		scenario float64
		lrMult   float64
		residual bool
		width    int
	}
	var settings []setting
	for _, v := range strings.Split(vals, ",") {
		v = strings.TrimSpace(v)
		switch key {
		case "batch":
			b, err := strconv.Atoi(v)
			if err != nil || b < 1 {
				return fmt.Errorf("-experiment: bad batch %q", v)
			}
			settings = append(settings, setting{name: "batch " + v, batch: b})
			continue
		case "lr_multiplier":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || !(f > 0) || math.IsInf(f, 0) || f > 100 {
				return fmt.Errorf("-experiment: bad learning-rate multiplier %q (want a finite value > 0)", v)
			}
			settings = append(settings, setting{name: "lr ×" + v, lrMult: f})
			continue
		case "width":
			w, err := strconv.Atoi(v)
			if err != nil || w < learner.Hidden || w > 512 {
				return fmt.Errorf("-experiment: bad width %q (want %d to 512)", v, learner.Hidden)
			}
			settings = append(settings, setting{name: "width " + v, width: w})
			continue
		case "critic":
			if v != "base" && v != "residual" {
				return fmt.Errorf("-experiment: bad critic %q (want base or residual)", v)
			}
			settings = append(settings, setting{name: "critic " + v, residual: v == "residual"})
			continue
		case "scenario":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f < 0 || f >= 1 {
				return fmt.Errorf("-experiment: bad scenario share %q (want 0 ≤ share < 1)", v)
			}
			settings = append(settings, setting{name: "scenario " + v, scenario: f})
			continue
		}
		st := setting{name: "fixed " + v}
		if v != "none" {
			for _, x := range strings.Split(v, "+") {
				n, err := strconv.Atoi(x)
				if err != nil {
					return fmt.Errorf("-experiment: bad version %q", x)
				}
				st.fixed = append(st.fixed, n)
			}
		}
		settings = append(settings, st)
	}
	start, startLabel, err := loadLineup(ctx, s, from)
	if err != nil {
		return fmt.Errorf("experiment start: %w", err)
	}
	if from == "latest" {
		err = s.PinLatest(ctx)
	} else {
		v, _ := strconv.Atoi(from)
		_, err = s.PinVersion(ctx, v)
	}
	if err != nil {
		return err
	}
	type anchor struct {
		label, role string
		l           arena.Lineup
	}
	inArchive := map[string]bool{}
	for _, st := range settings {
		for _, v := range st.fixed {
			inArchive[strconv.Itoa(v)] = true
		}
	}
	anchors := []anchor{{startLabel + " (experiment start)", "common start", start}}
	for _, a := range strings.Split(anchorList, ",") {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		l, label, err := loadLineup(ctx, s, a)
		if err != nil {
			return fmt.Errorf("anchor %s: %w", a, err)
		}
		role := "held out"
		if inArchive[a] {
			role = "fixed archive (not held out)"
		}
		anchors = append(anchors, anchor{label, role, l})
	}
	pairs := max(1, nets.benchPairs)
	if h2hPairs <= 0 {
		h2hPairs = pairs
	}
	cfg := engine.DefaultConfig()
	rep := expReport{Schema: 1, Revision: arena.BuildRevision(), Spec: spec, Games: games, Seeds: seeds, FirstSeed: firstSeed, From: from,
		StartLabel: startLabel, StartHash: start.Hash(), Pairs: pairs, H2HPairs: h2hPairs, Rule: screenRule}
	for _, an := range anchors {
		rep.Anchors = append(rep.Anchors, an.label)
		rep.AnchorInfo = append(rep.AnchorInfo, expAnchor{an.label, an.role, an.l.Hash()})
		log.Printf("experiment anchor %s: %s, networks %s", an.label, an.role, an.l.Hash())
	}
	inner := nets
	inner.benchPairs = 0 // the experiment benchmarks each arm itself
	log.Printf("experiment: %s, %d games per arm, %d seed(s), from %s, %d anchor(s), code %s", spec, games, seeds, startLabel,
		len(anchors), rep.Revision)
	if key == "scenario" {
		// one pool for every arm and seed: positions from the start networks'
		// own self-play, seeds apart from training and benchmarks
		t0 := time.Now()
		pool, err := arena.BuildScenarioPool(ctx, start, cfg, sources, 1, nets.trainParallel)
		if err != nil {
			return err
		}
		rep.Pool, rep.PoolSecs = pool, time.Since(t0).Seconds()
		inner.scenarios = pool
		log.Printf("scenario pool: %d positions from %d source games of %s in %v (by third: %v of %v; no candidate %v; %d rejected by replay); %s",
			len(pool.Scenarios), pool.Sources, startLabel, time.Since(t0).Round(time.Second), pool.Realised, pool.Quota,
			pool.NoCandidate, pool.Rejected, pool.Mix)
	}
	baseLR := map[*learner.Trainer]float64{}
	for _, b := range nets.agents {
		baseLR[b.Tactics], baseLR[b.Diplomacy] = b.Tactics.Cfg.LR, b.Diplomacy.Cfg.LR
	}
	var arms []*arm
	// training seed k sets the arm's game schedule (job seed 1,000,003·k) and
	// its benchmark seeds (k), so a confirmation with -exp-first-seed 2 is
	// independent of seed 1 in both
	for k := firstSeed; k < firstSeed+seeds; k++ {
		order := settings
		if (key == "critic" || key == "width") && (k-firstSeed)%2 == 1 {
			// alternate which arm trains first, seed by seed, against drift
			// in machine speed over a long run
			order = nil
			for i := len(settings) - 1; i >= 0; i-- {
				order = append(order, settings[i])
			}
		}
		for _, st := range order {
			a := &arm{label: fmt.Sprintf("%s, seed %d", st.name, k), setting: st.name, batch: st.batch, fixed: st.fixed,
				scenario: st.scenario, lrMult: st.lrMult, residual: st.residual, width: st.width, seed: k, games: games, vs: map[string]arena.BenchResult{},
				stats: &arena.TrainStats{}}
			rep.Order = append(rep.Order, a.label)
			arms = append(arms, a)
			start.Into(nets.agents)
			if got, want := arena.LineupFrom(nets.agents).WeightsHash(), start.WeightsHash(); got != want {
				return fmt.Errorf("arm %s: starts from networks %s, not the experiment start %s", a.label, got, want)
			}
			a.startW = start.WeightsHash()
			// the critic: every trainer gets a fresh residual (identical
			// deterministic hidden weights, zero readouts: it adds 0 at the
			// start) or none
			for _, b := range nets.agents {
				b.Tactics.SetResidual(a.residual)
				b.Diplomacy.SetResidual(a.residual)
			}
			// the actor's width: every policy head widened exactly (new units
			// with zero output weights; the critic keeps its width)
			if a.width > learner.Hidden {
				for _, name := range arena.AgentNames() {
					b := nets.agents[name]
					for _, tr := range []*learner.Trainer{b.Tactics, b.Diplomacy} {
						h, werr := tr.Widen(a.width)
						if werr != nil {
							return fmt.Errorf("arm %s: %w", a.label, werr)
						}
						if a.widenHash == "" {
							a.widenHash = h
						}
					}
				}
				log.Printf("experiment arm %s: policy heads widened to %d units (new units %s)", a.label, a.width, a.widenHash)
			}
			aw, cw, werr := widths(nets.agents)
			if werr != nil {
				return fmt.Errorf("arm %s: %w", a.label, werr)
			}
			if want := max(a.width, learner.Hidden); aw != want || cw != learner.Hidden {
				return fmt.Errorf("arm %s: actor width %d (want %d), critic width %d (want %d)", a.label, aw, want, cw, learner.Hidden)
			}
			// learning rate: every trainer (each agent's tactics and diplomacy:
			// one Adam step size for its policy and value heads) at base × the
			// arm's multiplier, back to base after the arm
			a.cfg, err = scaleLR(nets.agents, baseLR, a.lrMult)
			if err != nil {
				return err
			}
			log.Printf("experiment arm %s: learner settings %+v", a.label, a.cfg)
			// fixed lineups replace only recent snapshots, drawn apart, so both
			// arms put current networks in the same seats (arena.SelfPlay.PairedFixed)
			tp := &pgstore.TrainParams{Batch: a.batch, LeagueFixed: a.fixed, PairedFixed: key == "fixed"}
			if a.scenario > 0 {
				tp.ScenarioShare, tp.ScenarioSources = a.scenario, sources
				tp.ScenarioFrom, _ = strconv.Atoi(from)
			}
			p := pgstore.JobParams{Seats: arena.AgentNames(), Games: games, Seed: int64(1_000_003 * k), Train: tp}
			id, err := s.AddJob(ctx, "experiment: "+a.label, p)
			if err != nil {
				return err
			}
			if err := s.StartJob(ctx, id, worker); err != nil {
				return err
			}
			a.jobID = id
			log.Printf("experiment arm %s: job %d", a.label, id)
			run := inner
			run.stats = a.stats
			every, next := max(1, games/50), 0 // ~50 snapshots (a lineup is a few MB)
			run.progress = func(el time.Duration) {
				a.hours = el.Hours()
				if a.stats.Games >= next {
					a.snaps = append(a.snaps, armSnap{el, a.stats.Games, arena.LineupFrom(nets.agents)})
					next = a.stats.Games + every
				}
			}
			err = train(ctx, s, &pgstore.Job{ID: id, Label: "experiment: " + a.label, Params: p}, run)
			if _, rerr := scaleLR(nets.agents, baseLR, 1); rerr != nil {
				return rerr
			}
			_ = s.FinishJob(context.Background(), id, err)
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				a.failed = err
				log.Printf("experiment arm %s failed: %v", a.label, err)
				continue
			}
			a.end = arena.LineupFrom(nets.agents)
			a.endV = nets.agents["agent-1"].Tactics.Snapshot().Version
			if n := len(a.snaps); n == 0 || a.snaps[n-1].games != a.stats.Games {
				a.snaps = append(a.snaps, armSnap{time.Duration(a.hours * float64(time.Hour)), a.stats.Games, a.end})
			}
			if err := s.PinLatest(ctx); err != nil {
				return err
			}
			log.Printf("experiment arm %s: %d games (%d scenario starts, %d restore failures), %d updates, %d tactics decisions, %.0f game hours, %.2f h",
				a.label, a.stats.Games, a.stats.ScenarioGames, a.stats.ScenarioFailed, a.stats.Updates, a.stats.TacticsSteps, a.stats.SimHours, a.hours)
			for _, an := range anchors {
				a.vs[an.label] = runBench(ctx, s, id, a.end, an.l, fmt.Sprintf("%s → v%d", a.label, a.endV), an.label, pairs, int64(k), nets.trainParallel, cfg)
			}
		}
	}
	// arms against each other, seed by seed: at equal games, then at the
	// wall time of the faster arm
	var heads []expH2H
	for i, a := range arms {
		for _, b := range arms[i+1:] {
			if a.seed != b.seed || a.failed != nil || b.failed != nil {
				continue
			}
			la, lb := fmt.Sprintf("%s → v%d", a.label, a.endV), fmt.Sprintf("%s → v%d", b.label, b.endV)
			r := runBench(ctx, s, 0, a.end, b.end, la, lb, h2hPairs, int64(a.seed), nets.trainParallel, cfg)
			heads = append(heads, expH2H{"equal games", a.label, b.label, a.stats.Games, b.stats.Games, a.hours, b.hours, r})
			t := time.Duration(min(a.hours, b.hours) * float64(time.Hour))
			sa, okA := a.at(t)
			sb, okB := b.at(t)
			if !okA || !okB || (sa.games == a.stats.Games && sb.games == b.stats.Games) {
				continue // no earlier snapshot, or both ended by then: the same as equal games
			}
			r = runBench(ctx, s, 0, sa.l, sb.l, fmt.Sprintf("%s @%.1fh (%d games)", a.label, sa.elapsed.Hours(), sa.games),
				fmt.Sprintf("%s @%.1fh (%d games)", b.label, sb.elapsed.Hours(), sb.games), h2hPairs, int64(a.seed)+7919, nets.trainParallel, cfg)
			heads = append(heads, expH2H{"equal wall time", a.label, b.label, sa.games, sb.games, sa.elapsed.Hours(), sb.elapsed.Hours(), r})
		}
	}
	rep.HeadToHead = heads
	// held-out panel: each arm's equal-weight mean over held-out anchors
	heldOut := func(a *arm) *expAgg {
		var sh, sl, shh, d, dl, dh []float64
		for _, an := range anchors {
			if an.role != "held out" {
				continue
			}
			r := a.vs[an.label]
			sh, sl, shh = append(sh, r.Share), append(sl, r.ShareLo), append(shh, r.ShareHi)
			d, dl, dh = append(d, r.Diff), append(dl, r.DiffLo), append(dh, r.DiffHi)
		}
		if len(sh) == 0 {
			return nil
		}
		g := &expAgg{Anchors: len(sh)}
		g.Share, g.ShareLo, g.ShareHi = meanCI(sh, sl, shh)
		g.Diff, g.DiffLo, g.DiffHi = meanCI(d, dl, dh)
		return g
	}
	// clear degradation of treatment t against a held-out anchor, relative to control c
	degraded := func(t, c *arm) []string {
		var out []string
		for _, an := range anchors {
			if an.role != "held out" {
				continue
			}
			rt, rc := t.vs[an.label], c.vs[an.label]
			_, _, hi := meanCI([]float64{rt.Share, -rc.Share}, []float64{rt.ShareLo, -rc.ShareHi}, []float64{rt.ShareHi, -rc.ShareLo})
			if 2*hi < 0 { // meanCI halves a sum of two: the difference's upper bound is 2·hi
				out = append(out, an.label)
			}
		}
		return out
	}
	isControl := func(a *arm) bool {
		return a.scenario == 0 && len(a.fixed) == 0 && (a.lrMult == 0 || a.lrMult == 1) && !a.residual &&
			(a.width == 0 || a.width == learner.Hidden)
	}
	if key == "scenario" || key == "fixed" || key == "lr_multiplier" || key == "critic" || key == "width" {
		armOf := map[string]*arm{}
		for _, a := range arms {
			armOf[a.label] = a
		}
		for _, h := range heads {
			a, b := armOf[h.A], armOf[h.B]
			var sc expScreen
			var t, c *arm
			switch {
			case isControl(a) && !isControl(b):
				sc, t, c = screen(h.Basis, h.B, h.A, h.Result, false), b, a
			case isControl(b) && !isControl(a):
				sc, t, c = screen(h.Basis, h.A, h.B, h.Result, true), a, b
			default:
				continue
			}
			if sc.Degraded = degraded(t, c); len(sc.Degraded) > 0 && strings.HasPrefix(sc.Verdict, "promote") {
				sc.Verdict = "stop the treatment (clear degradation against held-out anchors: " + strings.Join(sc.Degraded, ", ") + ")"
			}
			rep.Screening = append(rep.Screening, sc)
		}
	}
	// across seeds: each training seed one paired sample (critic experiment)
	if len(rep.Screening) > 0 && (seeds > 1 || key == "critic" || key == "width") {
		var control string
		var treatments []string
		seen := map[string]bool{}
		for _, a := range arms {
			if isControl(a) {
				control = a.setting
			} else if !seen[a.setting] {
				seen[a.setting] = true
				treatments = append(treatments, a.setting)
			}
		}
		find := func(setting string, k int) *arm {
			for _, a := range arms {
				if a.setting == setting && a.seed == k {
					return a
				}
			}
			return nil
		}
		for _, tn := range treatments {
			var per []expSeedResult
			var failedT, failedC []string
			for k := firstSeed; k < firstSeed+seeds; k++ {
				t, c := find(tn, k), find(control, k)
				if t != nil && t.failed != nil {
					failedT = append(failedT, t.label)
				}
				if c != nil && c.failed != nil {
					failedC = append(failedC, c.label)
				}
				if t == nil || c == nil || t.failed != nil || c.failed != nil {
					continue
				}
				r := expSeedResult{Seed: k, Anchors: map[string]expContrast{}, TreatVsStart: t.vs[anchors[0].label],
					ControlVsStart: c.vs[anchors[0].label], TreatHours: t.hours, ControlHours: c.hours}
				gotTime := false
				for _, sc := range rep.Screening {
					if sc.Treatment != t.label || sc.Control != c.label {
						continue
					}
					if sc.Basis == "equal games" {
						r.Share, r.ShareLo, r.ShareHi, r.Diff, r.DiffLo, r.DiffHi = sc.Share, sc.ShareLo, sc.ShareHi, sc.Diff, sc.DiffLo, sc.DiffHi
					} else {
						r.TimeBasis, r.TimeShare, r.TimeDiff, gotTime = sc.Basis, sc.Share, sc.Diff, true
					}
				}
				if !gotTime { // no earlier snapshot differed: equal wall time is equal games
					r.TimeBasis, r.TimeShare, r.TimeDiff = "equal games (no earlier snapshot)", r.Share, r.Diff
				}
				var ps, pp []float64
				for _, an := range anchors {
					if an.role != "held out" {
						continue
					}
					x := contrast(t.vs[an.label], c.vs[an.label])
					r.Anchors[an.label] = x
					ps, pp = append(ps, x.ShareDiff), append(pp, x.PlaceDiff)
				}
				r.PanelShare, r.PanelPlace = describe(ps).Mean, describe(pp).Mean
				per = append(per, r)
			}
			// from the capacity experiment on, a stopped control also fails
			// rule 5 (docs/CAPACITY.md); the critic experiment's rule
			// counted treatment arms only
			allArms := key != "critic"
			rep.Across = append(rep.Across, summariseAcross(tn, control, per, failedT, failedC, allArms))
		}
		rep.AcrossRule = acrossRuleFor(key != "critic")
	}
	// summary
	var sb strings.Builder
	fmt.Fprintf(&sb, "\nexperiment results (%d games per arm; shares are of games won, with 95%% intervals over pairs of games)\n", games)
	for _, a := range arms {
		ea := expArm{Label: a.label, Setting: a.setting, Seed: a.seed, Job: a.jobID, EndV: a.endV, Hours: a.hours, Stats: a.stats,
			VsAnchors: a.vs, Start: a.startW, Fixed: a.fixed, LRMult: a.lrMult, Residual: a.residual, Learner: a.cfg,
			ActorWidth: max(a.width, learner.Hidden), CriticWidth: learner.Hidden, WidenHash: a.widenHash}
		if a.failed != nil {
			ea.Failed = a.failed.Error()
			rep.Arms = append(rep.Arms, ea)
			fmt.Fprintf(&sb, "  %-22s failed: %v\n", a.label, a.failed)
			continue
		}
		ea.EndHash = a.end.Hash()
		ea.HeldOut = heldOut(a)
		rep.Arms = append(rep.Arms, ea)
		fmt.Fprintf(&sb, "  %-22s → v%d  %.2f h (%.0f games/h), %d updates, %d tactics decisions, %.0f game hours learned from",
			a.label, a.endV, a.hours, float64(a.stats.Games)/max(a.hours, 1e-9), a.stats.Updates, a.stats.TacticsSteps, a.stats.SimHours)
		if a.scenario > 0 {
			fmt.Fprintf(&sb, ", %d scenario starts (%d restore failures)", a.stats.ScenarioGames, a.stats.ScenarioFailed)
		}
		sb.WriteString("\n")
		fmt.Fprintf(&sb, "      seats:")
		for _, k := range sortedKeys(a.stats.Seats) {
			name := k
			if i, err := strconv.Atoi(strings.TrimPrefix(k, "fixed ")); err == nil && strings.HasPrefix(k, "fixed ") && i < len(a.fixed) {
				name = fmt.Sprintf("v%d", a.fixed[i])
			}
			fmt.Fprintf(&sb, " %s %.1f%%", name, 100*float64(a.stats.Seats[k])/float64(max(1, 10*a.stats.Games)))
		}
		sb.WriteString("\n")
		for _, an := range anchors {
			r := a.vs[an.label]
			fmt.Fprintf(&sb, "      vs %-28s %3.0f%% (%2.0f–%2.0f%%)  place %+.2f (%+.2f..%+.2f)  [%s]\n", an.label, 100*r.Share, 100*r.ShareLo,
				100*r.ShareHi, r.Diff, r.DiffLo, r.DiffHi, an.role)
		}
		if g := ea.HeldOut; g != nil {
			fmt.Fprintf(&sb, "      held-out mean (%d)               %3.1f%% (%.1f–%.1f%%)  place %+.3f (%+.3f..%+.3f)\n", g.Anchors,
				100*g.Share, 100*g.ShareLo, 100*g.ShareHi, g.Diff, g.DiffLo, g.DiffHi)
		}
	}
	for _, h := range heads {
		fmt.Fprintf(&sb, "  [%s] %s vs %s: %.0f%% (%.0f–%.0f%%), place %+.2f (%+.2f..%+.2f)\n", h.Basis, h.A, h.B, 100*h.Result.Share,
			100*h.Result.ShareLo, 100*h.Result.ShareHi, h.Result.Diff, h.Result.DiffLo, h.Result.DiffHi)
	}
	for _, sc := range rep.Screening {
		fmt.Fprintf(&sb, "  screen [%s] %s vs %s: %.1f%% (%.1f–%.1f%%), place %+.3f: %s\n", sc.Basis, sc.Treatment, sc.Control,
			100*sc.Share, 100*sc.ShareLo, 100*sc.ShareHi, sc.Diff, sc.Verdict)
	}
	for _, x := range rep.Across {
		fmt.Fprintf(&sb, "  across seeds: %s vs %s (each seed weighted equally)\n", x.Treatment, x.Control)
		for _, r := range x.Seeds {
			fmt.Fprintf(&sb, "      seed %d: equal games %.1f%% (%.1f–%.1f%%) place %+.3f; %s %.1f%% place %+.3f; panel share %+.1f pts place %+.3f\n",
				r.Seed, 100*r.Share, 100*r.ShareLo, 100*r.ShareHi, r.Diff, r.TimeBasis, 100*r.TimeShare, r.TimeDiff, 100*r.PanelShare, r.PanelPlace)
		}
		fmt.Fprintf(&sb, "      mean: equal games %.1f%% (SD %.1f, range %.1f–%.1f) place %+.3f (SD %.3f); equal time %.1f%% place %+.3f; panel %+.1f pts place %+.3f; %d of %d seeds favour\n",
			100*x.Share.Mean, 100*x.Share.SD, 100*x.Share.Min, 100*x.Share.Max, x.Diff.Mean, x.Diff.SD, 100*x.TimeShare.Mean, x.TimeDiff.Mean,
			100*x.PanelShare.Mean, x.PanelPlace.Mean, x.Favouring, len(x.Seeds))
		fmt.Fprintf(&sb, "      verdict: %s\n", x.Verdict)
	}
	fmt.Fprintf(&sb, "  An interval that includes 50%% (place 0) is inconclusive, not a tie. The last arm's networks are now the latest;\n")
	fmt.Fprintf(&sb, "  to continue from another arm, tideworker -rollback-to its version (all are pinned).\n")
	log.Print(sb.String())
	if outPath != "" {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(outPath, append(b, '\n'), 0o644); err != nil {
			return err
		}
		log.Printf("experiment report: %s", outPath)
	}
	return nil
}

// widths are the policy and value heads' hidden widths, which must be the
// same in every agent's tactics and diplomacy networks.
func widths(agents map[string]*arena.Brains) (actor, critic int, err error) {
	for _, name := range arena.AgentNames() {
		b := agents[name]
		for _, tr := range []*learner.Trainer{b.Tactics, b.Diplomacy} {
			n := tr.Snapshot()
			for _, hn := range n.Heads {
				if actor == 0 {
					actor = len(hn.B)
				} else if len(hn.B) != actor {
					return 0, 0, fmt.Errorf("%s: policy heads of width %d and %d", n.Model, actor, len(hn.B))
				}
			}
			for _, vn := range n.Values {
				if critic == 0 {
					critic = len(vn.B)
				} else if len(vn.B) != critic {
					return 0, 0, fmt.Errorf("%s: value heads of width %d and %d", n.Model, critic, len(vn.B))
				}
			}
		}
	}
	return actor, critic, nil
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// scaleLR sets every trainer's learning rate to its base times mult (0 or
// 1: the base) and returns the effective settings per model family, which
// must be the same for every agent.
func scaleLR(agents map[string]*arena.Brains, base map[*learner.Trainer]float64, mult float64) (map[string]learner.Config, error) {
	if mult == 0 {
		mult = 1
	}
	out := map[string]learner.Config{}
	for _, b := range agents {
		for fam, t := range map[string]*learner.Trainer{"tactics": b.Tactics, "diplomacy": b.Diplomacy} {
			lr, ok := base[t]
			if !ok {
				return nil, fmt.Errorf("learning rate: no base for a %s trainer", fam)
			}
			t.Cfg.LR = lr * mult
			if c, seen := out[fam]; seen && c != t.Cfg {
				return nil, fmt.Errorf("learning rate: %s trainers differ (%+v vs %+v)", fam, c, t.Cfg)
			}
			out[fam] = t.Cfg
		}
	}
	return out, nil
}
