// Command tideworker runs simulation jobs from the Postgres job queue and
// streams every game into the database for the UI.
//
//	go run ./cmd/tideworker -db postgres://tide@127.0.0.1:5432/tidebound
//	go run ./cmd/tideworker -parallel 4 -llm-url http://127.0.0.1:11434/v1 -llm-model gpt-oss:20b
//
// Jobs are rows in the jobs table (the UI's "New run" form inserts them).
// After every game, the agents' shared tactics network learns from it and
// the new version is saved (table nets); -learn=false plays without training.
// Several workers can share one database; each job is claimed by one worker.
// LLM endpoints are worker settings, not job settings.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/learner"
	"tidebound/pgstore"
	"tidebound/policy"
)

func main() {
	host, _ := os.Hostname()
	dbURL := flag.String("db", envOr("TIDE_DB", pgstore.DefaultURL), "Postgres URL (or $TIDE_DB)")
	name := flag.String("name", host, "worker name (stale jobs of this name are requeued at start)")
	parallel := flag.Int("parallel", 2, "games of one job run at the same time")
	poll := flag.Duration("poll", 2*time.Second, "how often to look for queued jobs")
	once := flag.Bool("once", false, "exit when the queue is empty")
	llmURL := flag.String("llm-url", "", "OpenAI-compatible base URL for llm-* seats")
	llmModel := flag.String("llm-model", "", "model for llm-* seats")
	llmEffort := flag.String("llm-effort", "", "reasoning effort low|medium|high")
	learn := flag.Bool("learn", false, "also train the agents' networks on played games (they then sample as in training)")
	playTemp := flag.Float64("play-temp", 0.3, "how agents choose in played games: below 1 = closer to their best choice")
	lr := flag.Float64("lr", 0, "learning rate of both networks (default 3e-3)")
	trainParallel := flag.Int("train-parallel", runtime.NumCPU(), "training games at once (CPU cores to use)")
	exportNets := flag.String("export-nets", "", "write the latest networks (both models) to this JSON file and exit")
	importNets := flag.String("import-nets", "", "store the networks from this JSON file (from -export-nets) as the latest versions and exit")
	bench := flag.String("bench", "", `compare two lineups of agent networks in paired games, store the result and exit: "A:B", each "latest", "fresh" or a version (e.g. "latest:1500")`)
	benchPairs := flag.Int("bench-pairs", 100, "pairs of games per benchmark (each pair swaps seats on one map)")
	benchAnchor := flag.Int("bench-anchor", 0, "also benchmark each finished training run against this version (0 = only against the run's start)")
	exportAnalysis := flag.String("export-analysis", "", "write jobs, checks, benchmarks and sampled model metrics (no weights) to this .json.gz file for analysis, then exit")
	cpuProfile := flag.String("cpuprofile", "", "write a CPU profile of this worker to this file (inspect with: go tool pprof -top FILE)")
	recordDir := flag.String("record-dir", "", "write the orders of sampled training games here (job-N.jsonl), for tidepuzzle; off when empty")
	recordEvery := flag.Int("record-every", 64, "with -record-dir: record one training game in this many (it changes nothing in the game)")
	pin := flag.String("pin", "", `keep every agent's networks at this version ("latest" or a number) forever, then exit`)
	crossplay := flag.String("crossplay", "", `benchmark every pair of these lineups and print a win-share and behaviour table, then exit (e.g. "1500,4295,9000,latest")`)
	personaA := flag.String("bench-persona-a", "", "with -bench: every agent on side A uses this persona's hint (loyal, opportunist, paranoid, strategist)")
	personaB := flag.String("bench-persona-b", "", "with -bench: the same for side B")
	hintsA := flag.String("bench-hints-a", "", `with -bench: these heads of side A play their hint instead of the network (e.g. "escort,place")`)
	hintsB := flag.String("bench-hints-b", "", "with -bench: the same for side B")
	noResA := flag.Bool("bench-no-reserve-a", false, "with -bench: side A never offers attacks that commit the reserve (as before tactics revision 4)")
	noResB := flag.Bool("bench-no-reserve-b", false, "with -bench: the same for side B")
	atkHintA := flag.Float64("bench-attack-hint-a", 1, "with -bench: side A's attack head sees its hint input multiplied by this (1 = unchanged, 0 = unseen), for diagnosis")
	atkHintB := flag.Float64("bench-attack-hint-b", 1, "with -bench: the same for side B")
	rankA := flag.String("bench-attack-rank-a", "", "with -bench: re-rank side A's attacks (the network still decides whether to attack): probe (needs -bench-attack-probe), travel (shorter first) or policy (the network's own order: a no-op check)")
	rankB := flag.String("bench-attack-rank-b", "", "with -bench: the same for side B")
	rankProbe := flag.String("bench-attack-probe", "", "with -bench-attack-rank-a/-b probe: the frozen probe (tidepuzzle analyse -probe-out)")
	benchOut := flag.String("bench-out", "", "with -bench: also write the result, with its provenance (revision, networks, probe, flags), to this JSON file")
	attackDiag := flag.Int("attack-diag", 0, "play this many games with -attack-diag-of's networks at training temperature, learning nothing, print how the attack heads spread their probability (att_* metrics), then exit")
	attackDiagOf := flag.String("attack-diag-of", "latest", `with -attack-diag: the networks ("latest", "fresh" or a version)`)
	attackDiagHint := flag.Float64("attack-diag-hint", 1, "with -attack-diag: the attack heads see their hint input multiplied by this (1 = unchanged)")
	attackDiagOut := flag.String("attack-diag-out", "", `with -attack-diag: write the report (JSON) here (default "attack-diag-<networks>-x<factor>.json")`)
	experiment := flag.String("experiment", "", `run a controlled training experiment and exit, e.g. "batch=32,96": one training run per value (and seed) from the same networks, benchmarked against anchors and each other`)
	expFrom := flag.String("exp-from", "latest", "networks every arm of the experiment starts from (latest or a version; pinned)")
	expGames := flag.Int("exp-games", 48000, "training games per experiment arm")
	expSeeds := flag.Int("exp-seeds", 1, "independent training seeds per arm")
	expFirstSeed := flag.Int("exp-first-seed", 1, "with -experiment: the first training seed (e.g. 2 for a confirmation independent of an earlier seed-1 run; also sets fresh benchmark seeds)")
	expAnchors := flag.String("exp-anchors", "", `comma-separated fixed opponents each arm's result is benchmarked against (versions or "fresh"), besides its start`)
	expSources := flag.Int("exp-scenario-sources", 1000, "with -experiment scenario=…: source games for the scenario pool (up to 3 restart positions each)")
	expH2HPairs := flag.Int("exp-h2h-pairs", 0, "with -experiment: map pairs for each head-to-head between arms (0 = -bench-pairs, which still sets the anchor benchmarks)")
	expOut := flag.String("exp-out", "", "with -experiment: also write the results, with provenance, to this JSON file")
	rollbackTo := flag.Int("rollback-to", 0, "store every agent's networks as they were at this version (or the nearest kept one before it) as their latest versions and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := pgstore.Open(ctx, *dbURL)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if *crossplay != "" {
		if err := crossplayCmd(ctx, s, *crossplay, *benchPairs); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *attackDiag > 0 {
		l, label, err := loadLineup(ctx, s, *attackDiagOf)
		if err != nil {
			log.Fatal(err)
		}
		var hint *float64
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "attack-diag-hint" { // given, any value: recorded as given
				hint = attackDiagHint
			}
		})
		if hint != nil {
			label += fmt.Sprintf(" [attack hint ×%g]", *hint)
		}
		t0 := time.Now()
		m, tally, seatGames := arena.AttackDiagnosis(ctx, l, *attackDiag, 1, runtime.NumCPU(), engine.DefaultConfig(), hint)
		log.Printf("attack decisions of %s, %d games at training temperature, in %v:", label, *attackDiag, time.Since(t0).Round(time.Second))
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("  %-20s %.4f\n", k, m[k])
		}
		path := *attackDiagOut
		if path == "" {
			f := 1.0
			if hint != nil {
				f = *hint
			}
			path = fmt.Sprintf("attack-diag-%s-x%g.json", *attackDiagOf, f)
		}
		rep := attackDiagReport{Schema: 1, Networks: label, AttackHint: hint, Games: *attackDiag, Seed: 1,
			SeatGames: seatGames, Temperature: 1,
			Mode:    "frozen networks in every seat, sampling at training temperature, no learning (not recorded training decisions)",
			Metrics: m, Tallies: tally, Seconds: time.Since(t0).Seconds()}
		b, err := json.MarshalIndent(rep, "", " ")
		if err == nil {
			err = os.WriteFile(path, b, 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("report → %s", path)
		return
	}
	if *bench != "" {
		var opt arena.BenchOptions
		opt.PersonaA, opt.PersonaB = *personaA, *personaB
		opt.NoReserveA, opt.NoReserveB = *noResA, *noResB
		if *atkHintA != 1 {
			opt.AttackHintA = atkHintA
		}
		if *atkHintB != 1 {
			opt.AttackHintB = atkHintB
		}
		for _, h := range []struct {
			list string
			dst  *map[int]map[int]int
		}{{*hintsA, &opt.HintsA}, {*hintsB, &opt.HintsB}} {
			if h.list != "" {
				m, herr := arena.HintHeads(strings.Split(h.list, ","))
				if herr != nil {
					log.Fatal(herr)
				}
				*h.dst = m
			}
		}
		var probe *policy.AttackProbe
		if *rankProbe != "" {
			p, err := policy.LoadAttackProbe(*rankProbe)
			if err != nil {
				log.Fatal(err) // fail closed: never run untreated
			}
			probe = p
		}
		for _, x := range []struct {
			mode  string
			hints map[int]map[int]int
			dst   **arena.AttackRank
		}{{*rankA, opt.HintsA, &opt.AttackRankA}, {*rankB, opt.HintsB, &opt.AttackRankB}} {
			if x.mode == "" {
				continue
			}
			r := &arena.AttackRank{Mode: x.mode, Probe: probe}
			if err := r.Check(); err != nil {
				log.Fatal(err)
			}
			if _, ok := x.hints[int(policy.HeadAttack)]; ok {
				log.Fatal("-bench-attack-rank: that side's attack head plays its hint (-bench-hints); nothing to re-rank")
			}
			*x.dst = r
		}
		if err := benchCmd(ctx, s, *bench, *benchPairs, opt, *benchOut); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *cpuProfile != "" {
		f, perr := os.Create(*cpuProfile)
		if perr != nil {
			log.Fatal(perr)
		}
		if perr := pprof.StartCPUProfile(f); perr != nil {
			log.Fatal(perr)
		}
		defer pprof.StopCPUProfile()
		log.Printf("CPU profile to %s (stop the worker with Ctrl-C to finish it)", *cpuProfile)
	}
	if *exportAnalysis != "" {
		f, ferr := os.Create(*exportAnalysis + ".tmp")
		if ferr != nil {
			log.Fatal(ferr)
		}
		if ferr := s.AnalysisExport(ctx, f); ferr != nil {
			log.Fatal(ferr)
		}
		if ferr := f.Close(); ferr != nil {
			log.Fatal(ferr)
		}
		if ferr := os.Rename(*exportAnalysis+".tmp", *exportAnalysis); ferr != nil {
			log.Fatal(ferr)
		}
		st, _ := os.Stat(*exportAnalysis)
		log.Printf("wrote %s (%.1f MB)", *exportAnalysis, float64(st.Size())/1e6)
		return
	}
	if *pin != "" {
		if *pin == "latest" {
			err = s.PinLatest(ctx)
		} else if v, perr := strconv.Atoi(*pin); perr != nil {
			err = fmt.Errorf("-pin %q: want latest or a version", *pin)
		} else {
			var got map[string]int
			if got, err = s.PinVersion(ctx, v); err == nil {
				log.Printf("pinned %d networks (agent-1 tactics at v%d)", len(got), got["tactics/agent-1"])
			}
		}
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("pinned: those weights will never be dropped")
		return
	}
	if *rollbackTo > 0 {
		if err := rollback(ctx, s, *rollbackTo); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *exportNets != "" || *importNets != "" {
		if err := netsFile(ctx, s, *exportNets, *importNets); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := s.ResetStale(ctx, *name); err != nil {
		log.Fatal(err)
	}
	// every agent's own networks, from their latest stored versions; an agent
	// without its own yet starts from the shared networks trained before
	// agents had their own, or fresh ones. A stored network of an earlier
	// spec revision is migrated when the spec allows it (weights carried over
	// by feature name), else starts over; either way its version count goes on.
	var nets trainers
	nets.agents = map[string]*arena.Brains{}
	for _, agent := range arena.AgentNames() {
		var pair [2]*learner.Net
		for i, spec := range []learner.Spec{learner.TacticsSpec(), diplomat.DiplomacySpec()} {
			own := spec.ForAgent(agent)
			n, err := s.LatestNet(ctx, own.Model)
			if err != nil {
				log.Fatal(err)
			}
			if n == nil || !n.Compatible(own) {
				shared, err := s.LatestNet(ctx, spec.Model)
				if err != nil {
					log.Fatal(err)
				}
				switch {
				case n == nil && shared != nil && shared.Compatible(spec):
					n = shared.Clone()
					n.Model, n.Version = own.Model, 0
				case own.CanUpgrade(n):
					log.Printf("%s: stored network is an earlier revision; migrating its weights (v%d)", own.Model, n.Version)
				case n != nil:
					log.Printf("%s: stored network is for older inputs; starting it fresh (versions continue from v%d)", own.Model, n.Version)
				}
			}
			pair[i] = n
		}
		nets.agents[agent] = arena.NewBrains(agent, pair[0], pair[1], learner.Config{LR: *lr})
	}
	t, d := nets.agents["agent-1"].Tactics.Snapshot(), nets.agents["agent-1"].Diplomacy.Snapshot()
	log.Printf("agents' own networks loaded (agent-1: tactics v%d, diplomacy v%d, %d games trained)", t.Version, d.Version, t.Games)
	nets.playTemp = *playTemp
	nets.learn, nets.trainParallel = *learn, *trainParallel
	nets.benchPairs, nets.benchAnchor = *benchPairs, *benchAnchor
	nets.recordDir, nets.recordEvery = *recordDir, *recordEvery
	if *experiment != "" {
		if err := runExperiment(ctx, s, *name, nets, *experiment, *expFrom, *expGames, *expSeeds, *expFirstSeed, *expAnchors, *expSources, *expH2HPairs, *expOut); err != nil {
			log.Fatal(err)
		}
		return
	}
	mkLLM := func(persona string) *diplomat.LLM {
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
	// heartbeat: report in, and check the LLM, so the Runs page knows when
	// the voice can be used
	var current atomic.Int64
	go heartbeat(ctx, s, *name, *trainParallel, mkLLM("agent"), &current)
	log.Printf("worker %q waiting for jobs", *name)
	for ctx.Err() == nil {
		j, err := s.ClaimJob(ctx, *name)
		if err != nil {
			log.Printf("claim: %v", err)
		}
		if j == nil {
			if *once {
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(*poll):
			}
			continue
		}
		current.Store(j.ID)
		if j.Params.Train != nil {
			log.Printf("job %d: training, %d games", j.ID, j.Params.Games)
			err = train(ctx, s, j, nets)
		} else {
			log.Printf("job %d %q: %d games of %s", j.ID, j.Label, j.Params.Games, strings.Join(j.Params.Seats, ","))
			err = run(ctx, s, j, *parallel, mkLLM, nets)
		}
		if errors.Is(err, context.Canceled) {
			// shutting down: leave the job running; ResetStale requeues it next start
			log.Printf("job %d interrupted", j.ID)
			return
		}
		if err != nil {
			log.Printf("job %d failed: %v", j.ID, err)
		}
		_ = s.FinishJob(context.Background(), j.ID, err)
		if s.JobStatus(context.Background(), j.ID) == "paused" {
			log.Printf("job %d paused after %d games (resume it on the Runs page)", j.ID, s.JobGamesDone(context.Background(), j.ID))
		}
		current.Store(0)
	}
}

// heartbeat reports the worker every 5 s and checks its LLM every 15 s.
func heartbeat(ctx context.Context, s *pgstore.Store, name string, cores int, l *diplomat.LLM, job *atomic.Int64) {
	st := pgstore.WorkerStatus{Name: name, Cores: cores, LLMURL: l.URL, LLMModel: l.Model}
	var lastCheck time.Time
	for {
		if time.Since(lastCheck) >= 15*time.Second {
			c, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := l.Ready(c)
			cancel()
			st.LLMOK, st.LLMError, st.Checked, lastCheck = err == nil, "", time.Now(), time.Now()
			if err != nil {
				st.LLMError = err.Error()
			}
		}
		st.JobID = job.Load()
		if err := s.ReportWorker(ctx, st); err != nil && ctx.Err() == nil {
			log.Printf("heartbeat: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

type trainers struct {
	agents        map[string]*arena.Brains
	learn         bool // also learn from played (recorded) games
	playTemp      float64
	trainParallel int
	benchPairs    int // paired games benchmarked at the end of a run (0 = none)
	recordDir     string
	recordEvery   int
	benchAnchor   int // also benchmark against this version (0 = none)
	// experiments only: the scenario pool for scenario-start games, the
	// run's play and learning counts, and a hook after every update
	scenarios *arena.ScenarioPool
	stats     *arena.TrainStats
	progress  func(elapsed time.Duration)
}

// train runs a training job: fast self-play games, no LLM, nothing recorded
// but the networks (every update) and the job's progress.
func train(ctx context.Context, s *pgstore.Store, j *pgstore.Job, nets trainers) error {
	release, ok, err := s.TrainingLock(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("another worker is training on this database; run one training worker at a time")
	}
	defer release()
	p := j.Params
	t := *p.Train
	cfg := engine.DefaultConfig()
	for k, v := range p.Set {
		if err := cfg.Set(k, v); err != nil {
			return err
		}
	}
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	start := time.Now()
	sp := &arena.SelfPlay{Games: p.Games - j.GamesDone, Parallel: nets.trainParallel, Batch: t.Batch,
		EvalEvery: t.EvalEvery, EvalGames: t.EvalGames, Seed: p.Seed + int64(j.GamesDone), Cfg: cfg,
		EvalEveryGames: t.EvalEveryGames, LeagueEveryGames: t.LeagueEveryGames,
		OnGame: func(int) error {
			cancelled, err := s.JobGameDone(ctx, j.ID)
			if cancelled {
				cancel()
			}
			return err
		},
		OnUpdate: func(us []arena.Update, eval map[string]float64) error {
			for _, u := range us {
				if err := s.SaveNet(ctx, u.Net, j.ID, 0, &u.Metrics); err != nil {
					return err
				}
			}
			if eval != nil {
				played := j.GamesDone
				if len(us) > 0 {
					played = us[0].Net.Games
				}
				if err := s.SaveEval(ctx, j.ID, played, eval); err != nil {
					return err
				}
				if v, ok := eval["guard_cleared"]; ok {
					log.Printf("job %d: checks looked worse than the run's start, but a paired benchmark won %.0f%% (up to %.0f%%): no clear decline, carrying on",
						j.ID, 100*v, 100*eval["guard_bench_hi"])
				}
				past := "not yet (no earlier version saved)"
				if v, ok := eval["win_vs_past"]; ok {
					past = fmt.Sprintf("%.0f%%", 100*v)
				}
				log.Printf("job %d: after %v: wins vs untrained %.0f%%, vs this run's start %.0f%%, vs earlier versions %s", j.ID,
					time.Since(start).Round(time.Second), 100*eval["win_vs_start"], 100*eval["win_vs_run_start"], past)
			}
			return nil
		}}
	if sp.EvalEvery == 0 && sp.EvalEveryGames == 0 {
		sp.EvalEveryGames = 800 // a check every 800 training games, whatever the batch
	}
	if sp.LeagueEvery == 0 && sp.LeagueEveryGames == 0 {
		sp.LeagueEveryGames = 320 // a league snapshot every 320 training games
	}
	for _, v := range t.LeagueFixed { // frozen opponents kept in the league for good
		l, label, lerr := loadLineup(ctx, s, strconv.Itoa(v))
		if lerr != nil {
			return fmt.Errorf("league_fixed %d: %w", v, lerr)
		}
		sp.Fixed = append(sp.Fixed, l)
		log.Printf("job %d: %s stays in the league", j.ID, label)
	}
	sp.FixedShare = t.LeagueFixedShare
	sp.PairedFixed = t.PairedFixed
	if t.ScenarioShare > 0 {
		if nets.scenarios == nil {
			return fmt.Errorf("job %d: scenario starts need an experiment's scenario pool (tideworker -experiment scenario=…)", j.ID)
		}
		sp.Scenarios, sp.ScenarioShare = nets.scenarios, t.ScenarioShare
		log.Printf("job %d: %.0f%% of games start from %d scenarios", j.ID, 100*t.ScenarioShare, len(nets.scenarios.Scenarios))
	}
	sp.Stats = nets.stats
	if nets.progress != nil {
		onUpdate := sp.OnUpdate
		sp.OnUpdate = func(us []arena.Update, eval map[string]float64) error {
			if err := onUpdate(us, eval); err != nil {
				return err
			}
			nets.progress(time.Since(start))
			return nil
		}
	}
	if nets.recordDir != "" && nets.recordEvery > 0 { // sampled games for tidepuzzle
		if err := os.MkdirAll(nets.recordDir, 0o755); err != nil {
			return err
		}
		rf, err := os.OpenFile(filepath.Join(nets.recordDir, fmt.Sprintf("job-%d.jsonl", j.ID)), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer rf.Close()
		sp.RecordEvery = nets.recordEvery
		sp.OnRecord = func(r arena.GameRecord) error {
			b, err := json.Marshal(r)
			if err != nil {
				return err
			}
			_, err = rf.Write(append(b, '\n'))
			return err
		}
	}
	runStart := arena.LineupFrom(nets.agents)
	startV := nets.agents["agent-1"].Tactics.Snapshot().Version
	if sv := s.JobStartVersion(ctx, j.ID); sv == 0 {
		// a new run: keep the weights it starts from, to measure it by later
		if err := s.PinLatest(ctx); err != nil {
			return err
		}
		if err := s.SetJobStartVersion(ctx, j.ID, startV); err != nil {
			return err
		}
	} else if sv != startV { // resumed: measure against where the run really started
		if l, _, lerr := loadLineup(ctx, s, strconv.Itoa(sv)); lerr != nil {
			log.Printf("job %d: can't load its start (v%d), measuring from v%d: %v", j.ID, sv, startV, lerr)
		} else {
			runStart, startV = l, sv
			sp.Start = &runStart
		}
	}
	err = sp.Run(jobCtx, nets.agents)
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return nil // the job was cancelled from the UI
	}
	if err == nil && nets.benchPairs > 0 {
		endV := nets.agents["agent-1"].Tactics.Snapshot().Version
		end := arena.LineupFrom(nets.agents)
		runBench(ctx, s, j.ID, end, runStart, fmt.Sprintf("v%d (end of run)", endV), fmt.Sprintf("v%d (start of run)", startV),
			nets.benchPairs, p.Seed, nets.trainParallel, cfg)
		if nets.benchAnchor > 0 {
			if anchor, label, aerr := loadLineup(ctx, s, strconv.Itoa(nets.benchAnchor)); aerr != nil {
				log.Printf("job %d: benchmark anchor: %v", j.ID, aerr)
			} else {
				runBench(ctx, s, j.ID, end, anchor, fmt.Sprintf("v%d (end of run)", endV), label, nets.benchPairs, p.Seed, nets.trainParallel, cfg)
			}
		}
	}
	if errors.Is(err, arena.ErrRegressed) {
		// the guard put every agent back on its best networks: store them as
		// the latest versions, so a restart continues from there
		for _, a := range arena.AgentNames() {
			b := nets.agents[a]
			for _, tr := range []*learner.Trainer{b.Tactics, b.Diplomacy} {
				n := tr.Snapshot()
				if serr := s.SaveNet(ctx, n, j.ID, 0, &learner.Metrics{Model: n.Model, Version: n.Version, Games: n.Games}); serr != nil {
					return fmt.Errorf("%v (and saving the restored networks failed: %v)", err, serr)
				}
			}
		}
		log.Printf("job %d stopped: %v", j.ID, err)
	}
	return err
}

func run(ctx context.Context, s *pgstore.Store, j *pgstore.Job, parallel int, mkLLM func(string) *diplomat.LLM,
	nets trainers) error {
	p := j.Params
	if len(p.Seats) < 2 || len(p.Seats) > 10 {
		return fmt.Errorf("need 2-10 seats, got %d", len(p.Seats))
	}
	if p.Games <= 0 {
		p.Games = 1
	}
	opt := arena.Options{LLM: mkLLM, Reflect: p.Reflect, RL: p.RL, RLVersion: p.RLVersion, LoraLoaded: p.Lora,
		Voice: p.Voice}
	opt.Agents = nets.agents
	if nets.learn {
		opt.Temp = 1 // sample as in training, so the games can train them
	} else { // play close to their best, without changing them
		opt.Temp = nets.playTemp
		opt.Agents = map[string]*arena.Brains{}
		for a, b := range nets.agents {
			opt.Agents[a] = &arena.Brains{Tactics: learner.NewTrainer(b.Tactics.Spec, b.Tactics.Snapshot(), learner.Config{}),
				Diplomacy: learner.NewTrainer(b.Diplomacy.Spec, b.Diplomacy.Snapshot(), learner.Config{})}
		}
	}
	if p.Variety != nil {
		opt.Variety = *p.Variety
	}
	if p.Archive != "" {
		a, err := s.LoadArchive(ctx, p.Archive)
		if err != nil {
			return err
		}
		opt.Archive = a
	}
	roster := arena.New(opt)
	for _, n := range p.Seats {
		if _, err := roster.Bot(n); err != nil {
			return err
		}
	}
	mkcfg := func() (*engine.Config, error) {
		cfg := engine.DefaultConfig()
		for k, v := range p.Set {
			if err := cfg.Set(k, v); err != nil {
				return nil, err
			}
		}
		return cfg, nil
	}
	if _, err := mkcfg(); err != nil {
		return err
	}
	llmSeats := false
	for _, n := range p.Seats {
		llmSeats = llmSeats || strings.HasPrefix(n, "llm-") || (arena.IsAgent(n) && p.Voice)
	}
	if llmSeats {
		if err := waitForModel(ctx, mkLLM("strategist")); err != nil {
			return err
		}
	}
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	next := make(chan int)
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	for w := 0; w < max(1, parallel); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				cfg, _ := mkcfg()
				_, rec, err := s.Play(jobCtx, roster, p.Seats, p.Seed+int64(i), cfg, j.ID, p.FrameEveryH)
				if err == nil && rec != nil {
					err = llmHealth(rec)
				}
				if err == nil {
					var cancelled bool
					cancelled, err = s.JobGameDone(ctx, j.ID)
					if cancelled {
						cancel()
					}
				}
				if err != nil && !errors.Is(err, context.Canceled) {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					cancel()
				}
			}
		}()
	}
	// games_done > 0 when a requeued job resumes. With -parallel > 1 games
	// finish out of order, so a resumed job may replay or skip a few seeds.
feed:
	for i := j.GamesDone; i < p.Games; i++ {
		if s.JobStopped(ctx, j.ID) {
			cancel()
		}
		select {
		case next <- i:
		case <-jobCtx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// waitForModel blocks until the model server answers, for up to 15 minutes
// (a first start can be downloading and loading the model).
func waitForModel(ctx context.Context, l *diplomat.LLM) error {
	deadline := time.Now().Add(15 * time.Minute)
	for {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := l.Ready(c)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("model server at %s never became ready: %w", l.URL, err)
		}
		log.Printf("waiting for the model server at %s: %v", l.URL, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Second):
		}
	}
}

// llmHealth fails a job whose LLM seats mostly fell back to scripted play in
// a game, so a broken model server cannot quietly fill the database.
func llmHealth(rec *history.Record) error {
	calls, failed, last := 0, 0, ""
	for _, t := range rec.Turns {
		if t.Requests == 0 {
			continue
		}
		calls++
		if t.Error != "" {
			failed++
			last = t.Error
		}
	}
	if calls >= 10 && failed*2 > calls {
		return fmt.Errorf("LLM failing: %d of %d decisions in game %d failed (last: %s)", failed, calls, rec.Seed, last)
	}
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// runBench plays and stores a benchmark of a against b.
func runBench(ctx context.Context, s *pgstore.Store, jobID int64, a, b arena.Lineup, la, lb string, pairs int,
	seed int64, parallel int, cfg *engine.Config, opts ...arena.BenchOptions) arena.BenchResult {
	start := time.Now()
	r := arena.Benchmark(ctx, a, b, pairs, seed, parallel, cfg, opts...)
	log.Printf("benchmark %s vs %s: %d games, won %d-%d (%.0f%%, 95%% %.0f-%.0f%%), place reward %+.2f (%+.2f..%+.2f), ore %.0f vs %.0f, in %v",
		la, lb, r.Games, r.WinsA, r.WinsB, 100*r.Share, 100*r.ShareLo, 100*r.ShareHi, r.Diff, r.DiffLo, r.DiffHi,
		r.OreA, r.OreB, time.Since(start).Round(time.Second))
	if err := s.SaveBenchmark(ctx, jobID, la, lb, r.Games, r); err != nil {
		log.Printf("benchmark: %v", err)
	}
	return r
}

// loadLineup loads every agent's networks ("latest", "fresh" or a version).
func loadLineup(ctx context.Context, s *pgstore.Store, which string) (arena.Lineup, string, error) {
	return s.LoadLineup(ctx, which)
}

// benchCmd runs "A:B" (tideworker -bench).
func benchCmd(ctx context.Context, s *pgstore.Store, spec string, pairs int, opt arena.BenchOptions, outPath string) error {
	l, r, ok := strings.Cut(spec, ":")
	if !ok {
		return fmt.Errorf("-bench %q: want A:B, e.g. latest:1500", spec)
	}
	a, la, err := loadLineup(ctx, s, l)
	if err != nil {
		return err
	}
	b, lb, err := loadLineup(ctx, s, r)
	if err != nil {
		return err
	}
	if opt.PersonaA != "" {
		la += " [persona " + opt.PersonaA + "]"
	}
	if opt.PersonaB != "" {
		lb += " [persona " + opt.PersonaB + "]"
	}
	if opt.HintsA != nil {
		la += " [hints]"
	}
	if opt.HintsB != nil {
		lb += " [hints]"
	}
	if opt.NoReserveA {
		la += " [no reserve attacks]"
	}
	if opt.AttackHintA != nil {
		la += fmt.Sprintf(" [attack hint ×%g]", *opt.AttackHintA)
	}
	if opt.AttackHintB != nil {
		lb += fmt.Sprintf(" [attack hint ×%g]", *opt.AttackHintB)
	}
	if opt.NoReserveB {
		lb += " [no reserve attacks]"
	}
	if opt.AttackRankA != nil {
		la += " [attacks ranked by " + opt.AttackRankA.Mode + "]"
	}
	if opt.AttackRankB != nil {
		lb += " [attacks ranked by " + opt.AttackRankB.Mode + "]"
	}
	start := time.Now()
	res := runBench(ctx, s, 0, a, b, la, lb, pairs, 1, runtime.NumCPU(), engine.DefaultConfig(), opt)
	for _, x := range []struct {
		side string
		st   *policy.RankStats
	}{{"A", res.RankA}, {"B", res.RankB}} {
		if st := x.st; st != nil {
			log.Printf("side %s re-ranking: %d attack decisions (%d first picks), hold kept %d, attacks %d, eligible %d, changed %d (first %d, later %d), top agree %d, hold violations %d, invalid scores %d",
				x.side, st.Decisions, st.First, st.HoldKept, st.Attacks, st.Eligible, st.Changed, st.ChangedFirst, st.ChangedLater, st.TopAgree, st.HoldViolations, st.Invalid)
			if st.HoldViolations > 0 || st.MissingP > 0 {
				return fmt.Errorf("side %s: re-ranking broke the hold gate (%d) or lacked probabilities (%d): result invalid", x.side, st.HoldViolations, st.MissingP)
			}
		}
	}
	if outPath == "" {
		return nil
	}
	rep := benchReport{Schema: 1, Spec: spec, A: la, B: lb, HashA: a.Hash(), HashB: b.Hash(), PairsAsked: pairs, Seed: 1,
		Mode: "greedy (best choices), no reputations, paired games swapping seats on one map", Revision: arena.BuildRevision(),
		Args: os.Args[1:], Started: start.UTC().Format(time.RFC3339), Seconds: time.Since(start).Seconds(), CPUs: runtime.NumCPU(),
		Result: res, ShareB: 1 - res.Share, ShareBLo: 1 - res.ShareHi, ShareBHi: 1 - res.ShareLo,
		PlaceDiffB: -res.Diff, PlaceDiffBLo: -res.DiffHi, PlaceDiffBHi: -res.DiffLo}
	if res.Games > 0 {
		rep.GamesPerSecond = float64(res.Games) / rep.Seconds
	}
	for _, r := range []*arena.AttackRank{opt.AttackRankA, opt.AttackRankB} {
		if r != nil && r.Probe != nil {
			rep.Probe = r.Probe
		}
	}
	b2, err := json.MarshalIndent(rep, "", " ")
	if err == nil {
		err = os.WriteFile(outPath, b2, 0o644)
	}
	if err == nil {
		log.Printf("result → %s", outPath)
	}
	return err
}

// benchReport is what -bench-out writes (schema 1).
type benchReport struct {
	Schema         int                 `json:"schema_version"`
	Spec           string              `json:"spec"`
	A              string              `json:"a"`
	B              string              `json:"b"`
	HashA          string              `json:"networks_a_hash"`
	HashB          string              `json:"networks_b_hash"`
	PairsAsked     int                 `json:"pairs_asked"`
	Seed           int64               `json:"seed"` // game seeds are seed*7919+pair
	Mode           string              `json:"mode"`
	Revision       string              `json:"code_revision"`
	Args           []string            `json:"args"`
	Started        string              `json:"started"`
	Seconds        float64             `json:"seconds"`
	CPUs           int                 `json:"cpus"`
	GamesPerSecond float64             `json:"games_per_second"`
	Probe          *policy.AttackProbe `json:"probe,omitempty"`
	// side B's view (the treated side, usually): win share of decided
	// games and place reward minus A's, with pair-clustered 95% intervals
	ShareB       float64           `json:"share_b"`
	ShareBLo     float64           `json:"share_b_lo"`
	ShareBHi     float64           `json:"share_b_hi"`
	PlaceDiffB   float64           `json:"place_diff_b"`
	PlaceDiffBLo float64           `json:"place_diff_b_lo"`
	PlaceDiffBHi float64           `json:"place_diff_b_hi"`
	Result       arena.BenchResult `json:"result"`
}

// crossplayCmd benchmarks every pair of lineups (tideworker -crossplay) and
// prints win shares and each lineup's behaviour.
func crossplayCmd(ctx context.Context, s *pgstore.Store, list string, pairs int) error {
	type entry struct {
		label string
		l     arena.Lineup
	}
	var es []entry
	for _, w := range strings.Split(list, ",") {
		l, label, err := loadLineup(ctx, s, strings.TrimSpace(w))
		if err != nil {
			return err
		}
		es = append(es, entry{label, l})
	}
	type beh struct{ betray, alive, ore, n float64 }
	behs := make([]beh, len(es))
	share := map[[2]int]arena.BenchResult{}
	for i := range es {
		for j := i + 1; j < len(es); j++ {
			r := runBench(ctx, s, 0, es[i].l, es[j].l, es[i].label, es[j].label, pairs, 1, runtime.NumCPU(), engine.DefaultConfig())
			share[[2]int{i, j}] = r
			behs[i] = beh{behs[i].betray + r.BetrayA, behs[i].alive + r.AliveA, behs[i].ore + r.OreA, behs[i].n + 1}
			behs[j] = beh{behs[j].betray + r.BetrayB, behs[j].alive + r.AliveB, behs[j].ore + r.OreB, behs[j].n + 1}
		}
	}
	var sb strings.Builder
	sb.WriteString("\ncross-play: row's share of games won against column (95% interval over pairs)\n")
	fmt.Fprintf(&sb, "%-12s", "")
	for _, e := range es {
		fmt.Fprintf(&sb, " %-16s", e.label)
	}
	sb.WriteString("  betrayals/game  alive  ore\n")
	for i, e := range es {
		fmt.Fprintf(&sb, "%-12s", e.label)
		for j := range es {
			switch {
			case i == j:
				fmt.Fprintf(&sb, " %-16s", "–")
			case i < j:
				r := share[[2]int{i, j}]
				fmt.Fprintf(&sb, " %-16s", fmt.Sprintf("%.0f%% (%.0f–%.0f)", 100*r.Share, 100*r.ShareLo, 100*r.ShareHi))
			default:
				r := share[[2]int{j, i}]
				fmt.Fprintf(&sb, " %-16s", fmt.Sprintf("%.0f%% (%.0f–%.0f)", 100-100*r.Share, 100-100*r.ShareHi, 100-100*r.ShareLo))
			}
		}
		b := behs[i]
		if b.n > 0 {
			fmt.Fprintf(&sb, "  %14.1f  %4.0f%%  %4.0f", b.betray/b.n/5, 100*b.alive/b.n, b.ore/b.n)
		}
		sb.WriteString("\n")
	}
	sb.WriteString("betrayals/game are per agent of that lineup (5 seats a game); every pair is also stored as a benchmark.\n")
	log.Print(sb.String())
	return nil
}

// rollback stores all 20 models' weights from version v (or the nearest kept
// one before it: weights are kept every 250 versions) as their next
// versions. Every model is checked before anything is written.
func rollback(ctx context.Context, s *pgstore.Store, v int) error {
	// a training worker would overwrite the rollback with its own next update
	release, ok, err := s.TrainingLock(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("another worker is training on this database; stop it before rolling back")
	}
	defer release()
	type item struct {
		spec learner.Spec
		n    *learner.Net
		next int
	}
	var items []item
	for _, a := range arena.AgentNames() {
		for _, spec := range []learner.Spec{learner.TacticsSpec().ForAgent(a), diplomat.DiplomacySpec().ForAgent(a)} {
			n, err := s.NetAt(ctx, spec.Model, v)
			if err != nil {
				return err
			}
			if n == nil {
				return fmt.Errorf("%s: no weights kept at or before version %d", spec.Model, v)
			}
			from := n.Version
			if up, ok := spec.Upgrade(n, 1); ok {
				n = up
			}
			if err := n.Validate(spec); err != nil {
				return fmt.Errorf("%s v%d: %v", spec.Model, from, err)
			}
			latest, err := s.LatestVersion(ctx, spec.Model)
			if err != nil {
				return err
			}
			log.Printf("%s: v%d (%d games) becomes v%d", spec.Model, from, n.Games, latest+1)
			items = append(items, item{spec, n, latest + 1})
		}
	}
	for _, it := range items {
		it.n.Model, it.n.Version = it.spec.Model, it.next
		if err := s.SaveNet(ctx, it.n, 0, 0, &learner.Metrics{Model: it.spec.Model, Version: it.next, Games: it.n.Games}); err != nil {
			return err
		}
	}
	log.Printf("rolled back %d networks to version %d; restart the worker to train from there", len(items), v)
	return nil
}

// netsFile moves trained networks between databases (train on a big cloud
// machine, play at home): export writes every agent's latest networks;
// import stores them as each model's next version.
func netsFile(ctx context.Context, s *pgstore.Store, export, imp string) error {
	var models []learner.Spec
	for _, a := range arena.AgentNames() {
		models = append(models, learner.TacticsSpec().ForAgent(a), diplomat.DiplomacySpec().ForAgent(a))
	}
	if export != "" {
		out := map[string]*learner.Net{}
		for _, m := range models {
			n, err := s.LatestNet(ctx, m.Model)
			if err != nil {
				return err
			}
			if n == nil {
				return fmt.Errorf("no %s network stored yet (train first)", m.Model)
			}
			out[m.Model] = n
		}
		b, _ := json.Marshal(out)
		if err := os.WriteFile(export, b, 0o644); err != nil {
			return err
		}
		log.Printf("wrote %d networks (%d games trained) to %s", len(out), out[models[0].Model].Games, export)
		return nil
	}
	b, err := os.ReadFile(imp)
	if err != nil {
		return err
	}
	var in map[string]*learner.Net
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	for _, m := range models {
		n := in[m.Model]
		if up, ok := m.Upgrade(n, 1); ok {
			n = up
		}
		if err := n.Validate(m); err != nil {
			return fmt.Errorf("%s: no usable %s network in the file: %v", imp, m.Model, err)
		}
		in[m.Model] = n
	}
	for _, m := range models { // all checked: now store them
		n := in[m.Model]
		v, err := s.LatestVersion(ctx, m.Model)
		if err != nil {
			return err
		}
		n.Model, n.Version = m.Model, max(v, n.Version)+1
		if err := s.SaveNet(ctx, n, 0, 0, &learner.Metrics{Model: m.Model, Version: n.Version, Games: n.Games}); err != nil {
			return err
		}
	}
	log.Printf("stored %d networks as their models' next versions", len(models))
	return nil
}

// attackDiagReport is what -attack-diag writes (schema 1).
type attackDiagReport struct {
	Schema      int                `json:"schema_version"`
	Networks    string             `json:"networks"`
	AttackHint  *float64           `json:"attack_hint,omitempty"` // absent: hint input left alone
	Games       int                `json:"games"`
	Seed        int64              `json:"seed"`
	SeatGames   float64            `json:"seat_games"` // the denominator of "decisions" (per seat and game)
	Temperature float64            `json:"temperature"`
	Mode        string             `json:"mode"`
	Metrics     map[string]float64 `json:"metrics"`
	Tallies     policy.AttackDiag  `json:"tallies"` // raw sums: all decisions, first picks, later picks
	Seconds     float64            `json:"seconds"`
}
