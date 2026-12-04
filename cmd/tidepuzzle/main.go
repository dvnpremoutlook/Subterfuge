// Command tidepuzzle builds, certifies and evaluates tactical specialist
// puzzles (package puzzle). It never changes networks, rewards or rules.
//
//	tidepuzzle record   -checkpoint latest -games 100 -out recordings.jsonl
//	tidepuzzle generate -collection natural -input recordings.jsonl -out natural.jsonl
//	tidepuzzle generate -collection enhanced -input natural.jsonl -out enhanced.jsonl
//	tidepuzzle generate -collection extreme -n 100 -min-specs 6 -max-specs 12 -out extreme.jsonl
//	tidepuzzle generate -collection regression -out regression.jsonl
//	tidepuzzle verify   -input natural.jsonl
//	tidepuzzle evaluate -input natural.jsonl -checkpoint latest -out natural-report.json [-trace natural-trace.jsonl]
//	tidepuzzle analyse  -trace natural-trace.jsonl,enhanced-trace.jsonl -out analysis.json
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/pgstore"
	"tidebound/policy"
	"tidebound/puzzle"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	db := fs.String("db", envOr("TIDE_DB", pgstore.DefaultURL), "Postgres URL (or $TIDE_DB), for -checkpoint")
	checkpoint := fs.String("checkpoint", "latest", `networks to play: "latest", "fresh" or a version`)
	in := fs.String("input", "", "input file")
	out := fs.String("out", "", "output file")
	games := fs.Int("games", 100, "record: games to play")
	hours := fs.Float64("hours", 0, "record: game length in hours (0 = default config)")
	seed := fs.Int64("seed", 1, "random seed")
	parallel := fs.Int("parallel", runtime.NumCPU(), "games or puzzles at once")
	collection := fs.String("collection", "natural", "generate: natural, enhanced, extreme, regression or split (multi-order pilot from recordings, -n puzzles)")
	every := fs.Float64("every", 12, "generate natural: hours between positions examined")
	minSpecs := fs.Int("min-specs", 2, "generate natural: eligible specialists a source needs; extreme: fewest attacking specialists")
	maxSpecs := fs.Int("max-specs", 12, "generate extreme: most attacking specialists")
	perGame := fs.Int("per-game", 3, "generate natural: puzzles per game and family at most")
	variants := fs.Int("variants", 2, "generate enhanced: edited variants per natural puzzle")
	n := fs.Int("n", 100, "generate extreme: puzzles")
	limit := fs.Int("limit", 0, "keep at most this many puzzles (0 = all)")
	budget := fs.Int("budget", puzzle.DefaultBudget, "predictor calls per fight before the search is marked incomplete")
	greedy := fs.Bool("greedy", true, "evaluate: the policy plays its most likely choices (false: samples, as in training)")
	tracePath := fs.String("trace", "", "analyse: trace files to read, comma-separated; evaluate: write every attack decision of each puzzle, with all options, network score parts, probabilities and labels, to this JSONL file (slower: labels play each option forward)")
	atkHint := fs.Float64("attack-hint", 1, "evaluate: the attack head sees its hint input multiplied by this (1 = unchanged, 0 = unseen), for diagnosis")
	split := fs.String("split", "dev", "analyse: the one split to read (dev or validation; test is refused)")
	labels := fs.String("labels", "", "analyse: comma-separated label kinds (default all: "+strings.Join(puzzle.TraceLabels, ",")+")")
	folds := fs.Int("folds", 5, "analyse: grouped (by lineage) folds for the probes")
	boot := fs.Int("boot", 1000, "analyse: lineage bootstrap resamples")
	nearTol := fs.Float64("near", 0.02, "analyse: near collision when no feature differs by more than this")
	probeOut := fs.String("probe-out", "", "analyse: also fit the linear probe on the dev split's mixed decisions of -probe-collection and freeze it to this file (for tideworker -bench-attack-probe)")
	probeIn := fs.String("probe", "", "analyse: also score this frozen probe (e.g. fit on dev, checked with -split validation)")
	probeColl := fs.String("probe-collection", "natural", "analyse -probe-out: the collection to fit on")
	probeLabel := fs.String("probe-label", "pipeline", "analyse -probe-out: the label to fit")
	probeFeats := fs.String("probe-features", "mechanics", "analyse -probe-out: mechanics (without the hint and its rank) or all")
	fs.Parse(args)
	ctx := context.Background()
	opt := puzzle.Options{Budget: *budget, Seed: *seed}
	switch cmd {
	case "record":
		need(*out, "-out")
		l := lineup(ctx, *db, *checkpoint)
		recordGames(l, *games, *hours, *seed, *parallel, *out)
	case "generate":
		need(*out, "-out")
		var ps []puzzle.Puzzle
		switch *collection {
		case "natural":
			need(*in, "-input (recordings)")
			recs, err := puzzle.ReadRecords(*in)
			check(err)
			ps = puzzle.Mine(recs, puzzle.MineOptions{EveryH: *every, MinSpecs: *minSpecs, PerGame: *perGame, Options: opt})
		case "enhanced":
			need(*in, "-input (natural puzzles)")
			nat, err := puzzle.Read(*in)
			check(err)
			ps = puzzle.Enhance(nat, *variants, opt)
		case "extreme":
			ps = puzzle.Extreme(*n, *minSpecs, *maxSpecs, opt)
		case "regression":
			ps = puzzle.Regression()
		case "split":
			need(*in, "-input (recordings)")
			recs, err := puzzle.ReadRecords(*in)
			check(err)
			ps = puzzle.MineSplit(recs, puzzle.MineOptions{EveryH: *every, MinSpecs: *minSpecs, Options: opt}, max(1, *n))
		default:
			log.Fatalf("unknown collection %q", *collection)
		}
		if *limit > 0 && len(ps) > *limit {
			rand.New(rand.NewSource(*seed)).Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
			ps = ps[:*limit]
			sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
		}
		certified := certify(ps, opt, *parallel)
		m := puzzle.AssignSplits(certified)
		check(puzzle.Write(*out, certified))
		writeJSON(*out+".manifest.json", m)
		log.Printf("%d puzzles generated, %d certified → %s (manifest %s.manifest.json)", len(ps), len(certified), *out, *out)
		printCounts(certified)
	case "verify":
		need(*in, "-input")
		ps, err := puzzle.Read(*in)
		check(err)
		bad := 0
		for _, p := range ps {
			q := p
			o := opt
			if p.Answer != nil {
				o.Seed = p.Answer.CertSeed
			}
			q.Answer = nil
			if err := puzzle.Certify(&q, o); err != nil {
				log.Printf("%s: %v", p.ID, err)
				bad++
				continue
			}
			if q.Input.StateHash != p.Input.StateHash {
				log.Printf("%s: position rebuilds differently (%s, recorded %s)", p.ID, q.Input.StateHash, p.Input.StateHash)
				bad++
				continue
			}
			a, _ := json.Marshal(q.Answer)
			b, _ := json.Marshal(p.Answer)
			if string(a) != string(b) {
				log.Printf("%s: certificate differs when recomputed", p.ID)
				bad++
			}
		}
		if bad > 0 {
			log.Fatalf("%d of %d puzzles failed verification", bad, len(ps))
		}
		log.Printf("all %d puzzles verified: positions rebuild identically and certificates recompute the same", len(ps))
	case "analyse", "analyze":
		need(*tracePath, "-trace (one or more trace files, comma-separated)")
		hs, ds, err := puzzle.ReadTraces(strings.Split(*tracePath, ","))
		check(err)
		ao := puzzle.AnalyseOptions{Split: *split, Folds: *folds, Boot: *boot, Seed: *seed, NearTol: *nearTol}
		if *labels != "" {
			ao.Labels = strings.Split(*labels, ",")
		}
		if *probeIn != "" {
			fz, err := policy.LoadAttackProbe(*probeIn)
			check(err)
			ao.Frozen = fz
			log.Printf("frozen probe %s: %s %s %s, hash %.12s", *probeIn, fz.Collection, fz.Split, fz.Label, fz.Hash)
		}
		if *probeOut != "" {
			p, err := puzzle.FitProbe(hs, ds, ao, puzzle.ProbeSpec{Collection: *probeColl, Label: *probeLabel, Features: *probeFeats})
			check(err)
			b, err := json.MarshalIndent(p, "", "  ")
			check(err)
			check(os.WriteFile(*probeOut, b, 0o644))
			log.Printf("probe: %s %s %s (%s features), %d decisions, %d lineages, hash %.12s → %s",
				p.Collection, p.Split, p.Label, p.FeatureSet, p.Decisions, p.Lineages, p.Hash, *probeOut)
		}
		a, err := puzzle.Analyse(hs, ds, ao)
		check(err)
		fmt.Print(a.Text())
		if *out != "" {
			b, err := json.MarshalIndent(a, "", "  ")
			check(err)
			check(os.WriteFile(*out, b, 0o644))
			log.Printf("analysis → %s", *out)
		}
	case "evaluate":
		need(*in, "-input")
		ps, err := puzzle.Read(*in)
		check(err)
		l := lineup(ctx, *db, *checkpoint)
		rs := make([]puzzle.Result, len(ps))
		var eo puzzle.EvalOptions
		if hintGiven(fs) {
			eo.AttackHint = atkHint
		}
		eo.Trace = *tracePath != ""
		var wg sync.WaitGroup
		jobs := make(chan int)
		for w := 0; w < *parallel; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					rs[i] = puzzle.Evaluate(ps[i], l, *seed+int64(i), *greedy, eo)
				}
			}()
		}
		for i := range ps {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		groups, fails := puzzle.Summarise(rs)
		rep := puzzle.Report{Checkpoint: *checkpoint, Greedy: *greedy, Groups: groups, Failures: fails, Results: rs}
		rep.AttackHint = eo.AttackHint
		if *tracePath != "" {
			check(writeTrace(*tracePath, puzzle.NewTraceHeader(*checkpoint, *greedy, eo.AttackHint), rs))
		}
		if *out != "" {
			writeJSON(*out, rep)
		}
		fmt.Print(rep.Text())
		for k, v := range fails {
			fmt.Printf("  %s: %v\n", k, v)
		}
	default:
		usage()
	}
}

// certify certifies puzzles in parallel, dropping any that fail.
func certify(ps []puzzle.Puzzle, opt puzzle.Options, parallel int) []puzzle.Puzzle {
	ok := make([]bool, len(ps))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < max(1, parallel); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if err := puzzle.Certify(&ps[i], opt); err != nil {
					log.Printf("%s: %v (dropped)", ps[i].ID, err)
					continue
				}
				ok[i] = true
			}
		}()
	}
	for i := range ps {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var out []puzzle.Puzzle
	for i, p := range ps {
		if ok[i] {
			out = append(out, p)
		}
	}
	return out
}

func printCounts(ps []puzzle.Puzzle) {
	type k struct{ c, f, s string }
	counts := map[k]int{}
	incomplete, knife := 0, 0
	for _, p := range ps {
		counts[k{p.Collection, p.Family, p.Split}]++
		for _, c := range p.Answer.Certs {
			if c.Status != "exhaustive" {
				incomplete++
				break
			}
		}
		if p.Answer.KnifeEdge {
			knife++
		}
	}
	var keys []k
	for x := range counts {
		keys = append(keys, x)
	}
	sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
	for _, x := range keys {
		log.Printf("  %-10s %-19s %-10s %d", x.c, x.f, x.s, counts[x])
	}
	log.Printf("  %d with an incomplete search, %d knife-edge", incomplete, knife)
}

// recordGames plays games with every agent on lineup l, sampling as in
// training (no learning), recording every order, and writes the records.
func recordGames(l arena.Lineup, games int, hours float64, seed int64, parallel int, out string) {
	f, err := os.Create(out)
	check(err)
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan int)
	start := time.Now()
	for k := 0; k < max(1, parallel); k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				s := seed*1_000_003 + int64(i)
				names := arena.AgentNames()
				bots := make([]engine.Bot, len(names))
				for p, n := range names {
					bots[p] = arena.AgentSeat(n, l, nil, s*31+int64(p), false)
				}
				cfg := engine.DefaultConfig()
				if hours > 0 {
					cfg.MaxHours = hours
				}
				g := engine.New(bots, s, cfg, names)
				g.RecordOrders = true
				g.Run()
				b, _ := json.Marshal(arena.RecordOf(g))
				mu.Lock()
				w.Write(append(b, '\n'))
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < games; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	log.Printf("recorded %d games in %v → %s", games, time.Since(start).Round(time.Second), out)
}

func lineup(ctx context.Context, db, which string) arena.Lineup {
	if which == "fresh" {
		return arena.FreshLineup()
	}
	s, err := pgstore.Open(ctx, db)
	check(err)
	defer s.Close()
	l, label, err := s.LoadLineup(ctx, which)
	check(err)
	log.Printf("networks: %s", label)
	return l
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", " ")
	check(err)
	check(os.WriteFile(path, b, 0o644))
}

func need(v, name string) {
	if v == "" {
		log.Fatalf("%s is required", name)
	}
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
	fmt.Fprintln(os.Stderr, "usage: tidepuzzle record|generate|verify|evaluate|analyse [flags] (tidepuzzle <cmd> -h for flags)")
	os.Exit(2)
}

// hintGiven says whether -attack-hint was given (any value, 1 and 0 included).
func hintGiven(fs *flag.FlagSet) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "attack-hint" {
			given = true
		}
	})
	return given
}

// writeTrace writes the header line and every traced decision (JSONL).
func writeTrace(path string, h puzzle.TraceHeader, rs []puzzle.Result) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	n := 0
	err = enc.Encode(h)
	for _, r := range rs {
		for _, d := range r.Trace {
			if err == nil {
				err = enc.Encode(d)
				n++
			}
		}
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		log.Printf("trace: %d decisions → %s", n, path)
	}
	return err
}
