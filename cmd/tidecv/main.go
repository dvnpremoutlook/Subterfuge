// Command tidecv runs the strategic continuation-value pilot (package
// strategic): read-only, it never changes networks, rewards, rules or
// training.
//
//	tidecv run     -networks 15105 -states 10 -out smoke.jsonl
//	tidecv run     -networks 15105 -states 100 -out pilot.jsonl
//	tidecv analyse -in pilot.jsonl -out pilot-analysis.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/pgstore"
	"tidebound/strategic"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	db := fs.String("db", envOr("TIDE_DB", pgstore.DefaultURL), "Postgres URL (or $TIDE_DB), for -networks")
	networks := fs.String("networks", "", `run: the networks every seat plays: a version (pin one), "latest" or "fresh"`)
	states := fs.Int("states", 10, "run: decision states, one per independent source game")
	maxOpts := fs.Int("options", 6, "run: options per state, the network's choice and hold included")
	reps := fs.Int("reps", 16, "run: continuations per option (the first half choose, the rest confirm)")
	maxRuns := fs.Int("max-continuations", 9600, "run: refuse to start more continuations than this")
	seed := fs.Int64("seed", 1, "run: source games, selection and replicate seeds")
	parallel := fs.Int("parallel", runtime.NumCPU(), "run: games at once")
	strict := fs.Bool("strict", true, "run: stop before any continuation if a forced no-op doesn't reproduce its source game")
	in := fs.String("in", "", "analyse: the run's records")
	out := fs.String("out", "", "run: records (JSONL); analyse: the analysis (JSON)")
	boot := fs.Int("boot", 2000, "analyse: source-game resamples for intervals")
	fs.Parse(args)
	switch cmd {
	case "run":
		if *networks == "" || *out == "" {
			log.Fatal("-networks and -out are required")
		}
		l, label := lineup(context.Background(), *db, *networks)
		f, err := os.Create(*out)
		check(err)
		o := strategic.Options{States: *states, MaxOpts: *maxOpts, Reps: *reps, Seed: *seed, Parallel: *parallel, MaxRuns: *maxRuns, Strict: *strict}
		err = strategic.Pilot(l, label, engine.DefaultConfig(), o, f, log.Printf)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		check(err)
		log.Printf("records → %s (code %s)", *out, arena.BuildRevision())
	case "analyse", "analyze":
		if *in == "" {
			log.Fatal("-in is required")
		}
		rec, err := strategic.Read(*in)
		check(err)
		a := strategic.Analyse(rec, *boot, 1)
		fmt.Print(a.Text())
		if *out != "" {
			b, err := json.MarshalIndent(a, "", " ")
			check(err)
			check(os.WriteFile(*out, b, 0o644))
			log.Printf("analysis → %s", *out)
		}
	default:
		usage()
	}
}

func lineup(ctx context.Context, db, which string) (arena.Lineup, string) {
	if which == "fresh" {
		return arena.FreshLineup(), "untrained"
	}
	s, err := pgstore.Open(ctx, db)
	check(err)
	defer s.Close()
	l, label, err := s.LoadLineup(ctx, which)
	check(err)
	log.Printf("networks: %s (hash %s)", label, l.Hash())
	return l, label
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: tidecv run|analyse [flags] (tidecv <cmd> -h for flags)")
	os.Exit(2)
}
