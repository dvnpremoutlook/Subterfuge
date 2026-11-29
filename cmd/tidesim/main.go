// Command tidesim runs batches of bot games.
//
//	go run ./cmd/tidesim -games 100 -bots greedy,greedy,greedy-aggro,greedy-miner,random,passive -out results.csv
//	go run ./cmd/tidesim -games 1 -seed 7 -replay replay.json
//	go run ./cmd/tidesim -games 50 -set ship_speed=1.5 -set sonar_radius=30
//	go run ./cmd/tidesim -games 50 -archive archive.json -history hist -bots tuned,dip-opportunist,dip-loyal,greedy,greedy,greedy
//	go run ./cmd/tidesim -games 5 -workers 1 -history hist -bots llm-strategist,dip-opportunist,dip-loyal,tuned,greedy,greedy
package main

import (
	"context"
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

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/pgstore"
	"tidebound/policy"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// Replay is the -replay output: hourly full-view snapshots plus all events.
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
		"comma list from: "+strings.Join(arena.New(arena.Options{}).Names(), ", "))
	archPath := flag.String("archive", "", "tuned policy archive from tidetune (for tuned*, dip-*, llm-* seats)")
	histDir := flag.String("history", "", "directory for game records and reputations (read and appended)")
	dbURL := flag.String("db", "", "record every game into this Postgres database (reputations then come from it too)")
	archName := flag.String("archive-name", "", "load the tuned archive with this name from -db instead of -archive")
	frameEvery := flag.Float64("frame-every", 1, "with -db: hours between replay frames")
	llmURL := flag.String("llm-url", "", "OpenAI-compatible base URL (default $TIDE_LLM_URL or http://127.0.0.1:11434/v1)")
	llmModel := flag.String("llm-model", "", "model name (default $TIDE_LLM_MODEL or gpt-oss:20b)")
	llmEffort := flag.String("llm-effort", "", "reasoning effort low|medium|high (default $TIDE_LLM_EFFORT or low)")
	rankerPath := flag.String("ranker", "", "re-ranker weights from python/train_reinforce.py (for the ranked seat)")
	reflect := flag.Bool("reflect", false, "ask LLM agents for a lesson after each game")
	variety := flag.Float64("variety", 0.3, "chance a diplomat starts on a random archive elite")
	out := flag.String("out", "", "CSV of per-game results")
	replay := flag.String("replay", "", "write the first game's snapshots and events to this JSON file")
	every := flag.Float64("replay-every", 1, "hours between replay snapshots")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel games")
	var sets multi
	flag.Var(&sets, "set", "override a config field, e.g. -set ship_speed=1.5 (repeatable)")
	flag.Parse()

	names := strings.Split(*botList, ",")
	opt := arena.Options{Reflect: *reflect, Variety: *variety}
	if *archPath != "" {
		a, err := policy.Load(*archPath)
		if err != nil {
			fail("%v", err)
		}
		opt.Archive = a
	}
	if *rankerPath != "" {
		w, err := policy.LoadRanker(*rankerPath)
		if err != nil {
			fail("%v", err)
		}
		opt.Ranker = w
	}
	store, err := history.Open(*histDir)
	if err != nil {
		fail("%v", err)
	}
	opt.Store = store
	var db *pgstore.Store
	if *dbURL != "" {
		db, err = pgstore.Open(context.Background(), *dbURL)
		if err != nil {
			fail("%v", err)
		}
		defer db.Close()
		if *archName != "" {
			a, err := db.LoadArchive(context.Background(), *archName)
			if err != nil {
				fail("%v", err)
			}
			opt.Archive = a
		}
	}
	opt.LLM = func(persona string) *diplomat.LLM {
		l := diplomat.NewLLM(persona)
		if *llmURL != "" {
			l.URL = *llmURL
		}
		if *llmModel != "" {
			l.Model = *llmModel
		}
		if *llmEffort != "" {
			l.Effort = *llmEffort
		}
		return l
	}
	roster := arena.New(opt)
	for _, n := range names {
		if _, err := roster.Bot(n); err != nil {
			fail("%v", err)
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
	recs := make([]*history.Record, *games)
	var first *engine.Game
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < max(1, *workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				snap := 0.0
				if i == 0 && *replay != "" {
					snap = *every
				}
				var g *engine.Game
				var rec *history.Record
				var err error
				if db != nil {
					g, rec, err = db.Play(context.Background(), roster, names, *seed+int64(i), mkcfg(), 0, *frameEvery)
					if err == nil && *histDir != "" {
						err = store.Append(rec)
					}
				} else {
					g, rec, err = roster.Play(names, *seed+int64(i), mkcfg(), snap)
				}
				if err != nil {
					fail("%v", err)
				}
				results[i], recs[i] = g.Result, rec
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
		fmt.Printf("  %-16s %4d wins   %5.1f%% per seat\n", b, wins[b], 100*float64(wins[b])/(n*float64(seatsN[b])))
	}
	msgs, pacts, broken, fallbacks := 0, 0, 0, 0.0
	for _, r := range recs {
		msgs += len(r.Messages)
		broken += len(r.Breaches)
		for _, k := range r.Pacts {
			if k.StartedAt > 0 || k.Status == engine.PactActive || k.Status == engine.PactEnded || k.Status == engine.PactBroken {
				pacts++
			}
		}
		for k, v := range r.Extra {
			if strings.HasSuffix(k, "_fallback_turns") {
				fallbacks += v
			}
		}
	}
	if msgs > 0 {
		fmt.Printf("diplomacy per game: %.1f messages, %.1f pacts signed, %.1f broken\n", float64(msgs)/n, float64(pacts)/n, float64(broken)/n)
	}
	if fallbacks > 0 {
		fmt.Printf("LLM turns that fell back to the scripted brain: %.0f (is the server up?)\n", fallbacks)
	}
	if *histDir != "" {
		fmt.Printf("history: %d games in %s\n", len(store.Records()), *histDir)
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
