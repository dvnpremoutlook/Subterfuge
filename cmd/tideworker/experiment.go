package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/pgstore"
)

// arm is one training run of an experiment.
type arm struct {
	label  string
	batch  int
	fixed  []int // frozen league opponents
	seed   int
	end    arena.Lineup
	endV   int
	jobID  int64
	hours  float64
	games  int
	vs     map[string]arena.BenchResult // benchmarks against the anchors
	failed error
}

// runExperiment runs a controlled training experiment (tideworker
// -experiment): every arm trains for the same number of games from the same
// networks, with one setting changed, then is benchmarked against the
// experiment's start, fixed anchors and the other arms (paired games, 95%
// intervals). Each arm is a normal training job (it shows on the Learning
// page) whose final networks are pinned. Settings: "batch=32,96" (games per
// update) or "fixed=none,4295+1500" (frozen opponents kept in the league).
func runExperiment(ctx context.Context, s *pgstore.Store, worker string, nets trainers, spec, from string, games, seeds int,
	anchorList string) error {
	key, vals, ok := strings.Cut(spec, "=")
	if !ok || (key != "batch" && key != "fixed") {
		return fmt.Errorf("-experiment %q: want batch=32,96 or fixed=none,4295+1500", spec)
	}
	type setting struct {
		name  string
		batch int
		fixed []int
	}
	var settings []setting
	for _, v := range strings.Split(vals, ",") {
		v = strings.TrimSpace(v)
		if key == "batch" {
			b, err := strconv.Atoi(v)
			if err != nil || b < 1 {
				return fmt.Errorf("-experiment: bad batch %q", v)
			}
			settings = append(settings, setting{name: "batch " + v, batch: b})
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
		label string
		l     arena.Lineup
	}
	anchors := []anchor{{startLabel + " (experiment start)", start}}
	for _, a := range strings.Split(anchorList, ",") {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		l, label, err := loadLineup(ctx, s, a)
		if err != nil {
			return fmt.Errorf("anchor %s: %w", a, err)
		}
		anchors = append(anchors, anchor{label, l})
	}
	pairs := max(1, nets.benchPairs)
	cfg := engine.DefaultConfig()
	inner := nets
	inner.benchPairs = 0 // the experiment benchmarks each arm itself
	log.Printf("experiment: %s, %d games per arm, %d seed(s), from %s, %d anchor(s)", spec, games, seeds, startLabel, len(anchors))
	var arms []*arm
	for k := 1; k <= seeds; k++ {
		for _, st := range settings {
			a := &arm{label: fmt.Sprintf("%s, seed %d", st.name, k), batch: st.batch, fixed: st.fixed, seed: k, games: games,
				vs: map[string]arena.BenchResult{}}
			arms = append(arms, a)
			start.Into(nets.agents)
			p := pgstore.JobParams{Seats: arena.AgentNames(), Games: games, Seed: int64(1_000_003 * k),
				Train: &pgstore.TrainParams{Batch: a.batch, LeagueFixed: a.fixed}}
			id, err := s.AddJob(ctx, "experiment: "+a.label, p)
			if err != nil {
				return err
			}
			if err := s.StartJob(ctx, id, worker); err != nil {
				return err
			}
			a.jobID = id
			log.Printf("experiment arm %s: job %d", a.label, id)
			t0 := time.Now()
			err = train(ctx, s, &pgstore.Job{ID: id, Label: "experiment: " + a.label, Params: p}, inner)
			_ = s.FinishJob(context.Background(), id, err)
			a.hours = time.Since(t0).Hours()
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
			if err := s.PinLatest(ctx); err != nil {
				return err
			}
			for _, an := range anchors {
				a.vs[an.label] = runBench(ctx, s, id, a.end, an.l, fmt.Sprintf("%s → v%d", a.label, a.endV), an.label, pairs, int64(k), nets.trainParallel, cfg)
			}
		}
	}
	// arms against each other, seed by seed
	type h2h struct {
		a, b string
		r    arena.BenchResult
	}
	var heads []h2h
	for i, a := range arms {
		for _, b := range arms[i+1:] {
			if a.seed != b.seed || a.failed != nil || b.failed != nil {
				continue
			}
			r := runBench(ctx, s, 0, a.end, b.end, fmt.Sprintf("%s → v%d", a.label, a.endV), fmt.Sprintf("%s → v%d", b.label, b.endV),
				pairs, int64(a.seed), nets.trainParallel, cfg)
			heads = append(heads, h2h{a.label, b.label, r})
		}
	}
	// summary
	var sb strings.Builder
	fmt.Fprintf(&sb, "\nexperiment results (%d games per arm; shares are of games won, with 95%% intervals over pairs of games)\n", games)
	for _, a := range arms {
		if a.failed != nil {
			fmt.Fprintf(&sb, "  %-18s failed: %v\n", a.label, a.failed)
			continue
		}
		fmt.Fprintf(&sb, "  %-18s → v%d  %.2f h (%.0f games/h)\n", a.label, a.endV, a.hours, float64(a.games)/a.hours)
		for _, an := range anchors {
			r := a.vs[an.label]
			fmt.Fprintf(&sb, "      vs %-28s %3.0f%% (%2.0f–%2.0f%%)  place %+.2f (%+.2f..%+.2f)\n", an.label, 100*r.Share, 100*r.ShareLo,
				100*r.ShareHi, r.Diff, r.DiffLo, r.DiffHi)
		}
	}
	for _, h := range heads {
		fmt.Fprintf(&sb, "  %s vs %s: %.0f%% (%.0f–%.0f%%), place %+.2f (%+.2f..%+.2f)\n", h.a, h.b, 100*h.r.Share, 100*h.r.ShareLo,
			100*h.r.ShareHi, h.r.Diff, h.r.DiffLo, h.r.DiffHi)
	}
	fmt.Fprintf(&sb, "  An interval that includes 50%% (place 0) is inconclusive, not a tie. The last arm's networks are now the latest;\n")
	fmt.Fprintf(&sb, "  to continue from another arm, tideworker -rollback-to its version (all are pinned).\n")
	log.Print(sb.String())
	return nil
}
