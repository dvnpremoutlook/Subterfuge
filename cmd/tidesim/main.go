// Command tidesim runs batches of bot games.
//
//	go run ./cmd/tidesim -games 100 -bots greedy,greedy,greedy-aggro,greedy-miner,random,passive -out results.csv
//	go run ./cmd/tidesim -games 1 -seed 7 -replay replay.json
//	go run ./cmd/tidesim -games 50 -set ship_speed=1.5 -set sonar_radius=30
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tidebound/bots"
	"tidebound/engine"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// Replay is the file format the web UI loads.
type Replay struct {
	Meta struct {
		Seed int64    `json:"seed"`
		Bots []string `json:"bots"`
	} `json:"meta"`
	Snapshots []*engine.Observation `json:"snapshots"`
	Events    []engine.Event        `json:"events"`
	Result    *engine.Result        `json:"result"`
}

func main() {
	games := flag.Int("games", 20, "number of games")
	seed := flag.Int64("seed", 0, "first seed")
	botList := flag.String("bots", "greedy,greedy,greedy,greedy,random,random",
		"comma list from: "+strings.Join(bots.Names(), ", "))
	out := flag.String("out", "", "CSV of per-game results")
	replay := flag.String("replay", "", "JSON replay of the first game (open it in the web UI)")
	every := flag.Float64("replay-every", 1, "hours between replay snapshots")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel games")
	var sets multi
	flag.Var(&sets, "set", "override a config field, e.g. -set ship_speed=1.5 (repeatable)")
	flag.Parse()

	names := strings.Split(*botList, ",")
	for _, n := range names {
		if bots.Factories[n] == nil {
			fail("unknown bot %q", n)
		}
	}
	mkcfg := func() *engine.Config {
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
		return cfg
	}
	mkcfg()

	t0 := time.Now()
	results := make([]*engine.Result, *games)
	var first *engine.Game
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < max(1, *workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				var seatsB []engine.Bot
				for _, n := range names {
					seatsB = append(seatsB, bots.Factories[n]())
				}
				g := engine.New(seatsB, *seed+int64(i), mkcfg(), names)
				if i == 0 && *replay != "" {
					g.SnapshotEveryH = *every
				}
				results[i] = g.Run()
				if i == 0 {
					first = g
				}
			}
		}()
	}
	for i := 0; i < *games; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	if *out != "" {
		writeCSV(*out, results, names, *seed)
	}
	if *replay != "" && first != nil {
		var r Replay
		r.Meta.Seed, r.Meta.Bots = first.Seed, names
		r.Snapshots, r.Events, r.Result = first.Snapshots, first.Events, first.Result
		f, err := os.Create(*replay)
		if err != nil {
			fail("%v", err)
		}
		if err := json.NewEncoder(f).Encode(r); err != nil {
			fail("%v", err)
		}
		f.Close()
	}

	dt := time.Since(t0).Seconds()
	n := float64(len(results))
	hours := 0.0
	wins, reasons, seatsN := map[string]int{}, map[string]int{}, map[string]int{}
	for _, r := range results {
		hours += r.Hours
		reasons[r.Reason]++
		if r.Winner >= 0 {
			wins[names[r.Winner]]++
		} else {
			wins["none"]++
		}
	}
	for _, b := range names {
		seatsN[b]++
	}
	fmt.Printf("%d games in %.1fs (%.3fs/game)\n", len(results), dt, dt/n)
	fmt.Printf("avg length: %.1f h\n", hours/n)
	fmt.Printf("end reasons: %v\n", reasons)
	fmt.Println("wins by bot type (win rate per seat):")
	var keys []string
	for k := range seatsN {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, b := range keys {
		fmt.Printf("  %-14s %4d wins   %5.1f%% per seat\n", b, wins[b], 100*float64(wins[b])/(n*float64(seatsN[b])))
	}
}

func writeCSV(path string, results []*engine.Result, names []string, seed int64) {
	f, err := os.Create(path)
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	head := []string{"seed", "winner", "winner_bot", "reason", "hours"}
	for p := range names {
		head = append(head, fmt.Sprintf("ore_%d", p), fmt.Sprintf("ports_%d", p))
	}
	_ = w.Write(head)
	for i, r := range results {
		wb := ""
		if r.Winner >= 0 {
			wb = names[r.Winner]
		}
		row := []string{strconv.FormatInt(seed+int64(i), 10), strconv.Itoa(r.Winner), wb, r.Reason,
			strconv.FormatFloat(r.Hours, 'f', 2, 64)}
		for p := range names {
			row = append(row, strconv.FormatFloat(r.Ore[p], 'f', 2, 64), strconv.Itoa(r.Ports[p]))
		}
		_ = w.Write(row)
	}
	w.Flush()
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "tidesim: "+f+"\n", a...)
	os.Exit(2)
}
