// Command tidetune searches policy genomes with MAP-Elites and writes an
// archive of diverse elites (one per behaviour cell) for agents to play.
//
//	go run ./cmd/tidetune -iters 400 -games 12 -out archive.json
//	go run ./cmd/tidetune -resume archive.json -iters 400 -out archive.json
//
// Every candidate plays -games games of -players seats against the scripted
// bots plus the current elites (a league, refreshed every batch). A candidate
// that looks better than a cell's incumbent is compared with it on the same
// seeds before it replaces it, so lucky seeds do not fill the archive.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"tidebound/engine"
	"tidebound/pgstore"
	"tidebound/policy"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

type cand struct {
	g     policy.Genome
	seeds []int64
	res   policy.EvalResult
}

func main() {
	iters := flag.Int("iters", 200, "candidates to evaluate")
	games := flag.Int("games", 12, "games per evaluation")
	players := flag.Int("players", 6, "seats per game")
	batch := flag.Int("batch", 8, "candidates per batch (fixed, so results do not depend on -workers)")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel evaluations")
	seed := flag.Int64("seed", 1, "search seed")
	sigma := flag.Float64("sigma", 0.12, "mutation size as a fraction of each knob's range")
	randomInit := flag.Int("init", 16, "random genomes in the initial population")
	out := flag.String("out", "archive.json", "archive output")
	resume := flag.String("resume", "", "start from this archive")
	dbURL := flag.String("db", "", "also save the archive to this Postgres database (and resume from it)")
	name := flag.String("name", "main", "archive name in -db")
	var sets multi
	flag.Var(&sets, "set", "override a config field (repeatable)")
	flag.Parse()

	cfg := engine.DefaultConfig()
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			fail("bad -set %q", kv)
		}
		if err := cfg.Set(k, v); err != nil {
			fail("%v", err)
		}
	}

	arch := &policy.Archive{}
	if *resume != "" {
		a, err := policy.Load(*resume)
		if err != nil {
			fail("%v", err)
		}
		arch = a
	}
	var db *pgstore.Store
	if *dbURL != "" {
		var err error
		db, err = pgstore.Open(context.Background(), *dbURL)
		if err != nil {
			fail("%v", err)
		}
		defer db.Close()
		if *resume == "" {
			if a, err := db.LoadArchive(context.Background(), *name); err == nil {
				arch = a
				fmt.Printf("resuming archive %q from the database (%d evals)\n", *name, a.Evals)
			}
		}
	}
	rng := rand.New(rand.NewSource(*seed))
	nextSeed := *seed*1_000_003 + int64(arch.Evals)*int64(*games)
	seedsFor := func() []int64 {
		s := make([]int64, *games)
		for i := range s {
			s[i] = nextSeed
			nextSeed++
		}
		return s
	}

	var queue []policy.Genome
	if len(arch.Elites) == 0 {
		d := policy.DefaultGenome()
		aggro := d.Clone()
		aggro.Aggression, aggro.Margin, aggro.RigAt = 1, 2, 10
		miner := d.Clone()
		miner.Aggression, miner.RigAt, miner.Reserve = 0.3, 6, 15
		queue = append(queue, d, aggro, miner)
		for i := 0; i < *randomInit; i++ {
			queue = append(queue, policy.Random(rng))
		}
	}
	child := func() policy.Genome {
		if len(queue) > 0 {
			g := queue[0]
			queue = queue[1:]
			return g
		}
		a := arch.Elites[rng.Intn(len(arch.Elites))].Genome
		if len(arch.Elites) > 1 && rng.Float64() < 0.25 {
			b := arch.Elites[rng.Intn(len(arch.Elites))].Genome
			a = policy.Crossover(a, b, rng)
		}
		return a.Mutate(rng, *sigma)
	}

	t0 := time.Now()
	inserted := 0
	for done := 0; done < *iters; {
		n := min(*batch, *iters-done)
		pool := policy.League(arch)
		cs := make([]*cand, n)
		for i := range cs {
			cs[i] = &cand{g: child(), seeds: seedsFor()}
		}
		parallel(cs, *workers, func(c *cand) { c.res = policy.Evaluate(c.g, pool, c.seeds, *players, cfg) })

		// Challengers that beat an incumbent's record are re-matched against
		// it on the challenger's own seeds (common random numbers).
		type duel struct {
			c   *cand
			old *policy.Elite
			res policy.EvalResult
		}
		var duels []*duel
		for _, c := range cs {
			if old := arch.Get(policy.CellOf(c.res.Desc)); old != nil && c.res.Fitness > old.Fitness {
				duels = append(duels, &duel{c: c, old: old})
			}
		}
		parallel(duels, *workers, func(d *duel) {
			d.res = policy.Evaluate(d.old.Genome, pool, d.c.seeds, *players, cfg)
		})
		for _, d := range duels {
			o := d.old
			o.Fitness = (o.Fitness*float64(o.Games) + d.res.Fitness*float64(d.res.Games)) / float64(o.Games+d.res.Games)
			o.Games += d.res.Games
			if d.c.res.Fitness <= d.res.Fitness { // lost the rematch
				d.c.res.Fitness = -1
			}
		}
		for _, c := range cs {
			if c.res.Fitness < 0 {
				continue
			}
			e := &policy.Elite{Cell: policy.CellOf(c.res.Desc), Desc: c.res.Desc, Fitness: c.res.Fitness,
				Games: c.res.Games, Genome: c.g}
			if arch.Offer(e) {
				inserted++
			}
		}
		done += n
		arch.Evals += n
		if err := arch.Save(*out); err != nil {
			fail("%v", err)
		}
		if db != nil {
			if err := db.SaveArchive(context.Background(), *name, arch); err != nil {
				fail("%v", err)
			}
		}
		best := arch.Best()
		fmt.Printf("[%5.0fs] %4d/%d evals  cells %2d/%d  inserts %3d  best %.3f (%d games)\n",
			time.Since(t0).Seconds(), done, *iters, len(arch.Elites), policy.Bins*policy.Bins, inserted,
			best.Fitness, best.Games)
	}
	printGrid(arch)
}

func parallel[T any](xs []T, workers int, f func(T)) {
	jobs := make(chan T)
	var wg sync.WaitGroup
	for w := 0; w < max(1, workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for x := range jobs {
				f(x)
			}
		}()
	}
	for _, x := range xs {
		jobs <- x
	}
	close(jobs)
	wg.Wait()
}

func printGrid(a *policy.Archive) {
	fmt.Println("\nfitness by cell (rows: share of attacks on players, low→high; cols: first rig, early→late/never)")
	for i := 0; i < policy.Bins; i++ {
		var row []string
		for j := 0; j < policy.Bins; j++ {
			if e := a.Get([2]int{i, j}); e != nil {
				row = append(row, fmt.Sprintf("%.2f", e.Fitness))
			} else {
				row = append(row, "  · ")
			}
		}
		fmt.Println("  " + strings.Join(row, "  "))
	}
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "tidetune: "+f+"\n", a...)
	os.Exit(2)
}
