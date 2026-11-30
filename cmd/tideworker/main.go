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
	"runtime"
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
	learn := flag.Bool("learn", true, "train the agents' networks after every played game")
	lr := flag.Float64("lr", 0, "learning rate of both networks (default 1e-2)")
	trainParallel := flag.Int("train-parallel", runtime.NumCPU(), "training games at once (CPU cores to use)")
	exportNets := flag.String("export-nets", "", "write the latest networks (both models) to this JSON file and exit")
	importNets := flag.String("import-nets", "", "store the networks from this JSON file (from -export-nets) as the latest versions and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := pgstore.Open(ctx, *dbURL)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if *exportNets != "" || *importNets != "" {
		if err := netsFile(ctx, s, *exportNets, *importNets); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := s.ResetStale(ctx, *name); err != nil {
		log.Fatal(err)
	}
	// the two networks: loaded from the latest stored versions
	var nets trainers
	for _, m := range []struct {
		spec learner.Spec
		dst  **learner.Trainer
	}{{learner.TacticsSpec(), &nets.tac}, {diplomat.DiplomacySpec(), &nets.dip}} {
		n, err := s.LatestNet(ctx, m.spec.Model)
		if err != nil {
			log.Fatal(err)
		}
		if n == nil { // none stored (or only incompatible old ones): number on from the last version
			v, _ := s.LatestVersion(ctx, m.spec.Model)
			n = learner.New(m.spec, 1)
			n.Version = v
		}
		*m.dst = learner.NewTrainer(m.spec, n, learner.Config{LR: *lr})
		v := (*m.dst).Snapshot()
		log.Printf("%s network v%d (%d games trained)", m.spec.Model, v.Version, v.Games)
	}
	nets.learn, nets.trainParallel = *learn, *trainParallel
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
	tac, dip      *learner.Trainer
	learn         bool // also learn from played (recorded) games
	trainParallel int
}

// train runs a training job: fast self-play games, no LLM, nothing recorded
// but the networks (every update) and the job's progress.
func train(ctx context.Context, s *pgstore.Store, j *pgstore.Job, nets trainers) error {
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
				log.Printf("job %d: v%d after %v: %v", j.ID, us[0].Net.Version, time.Since(start).Round(time.Second), eval)
			}
			return nil
		}}
	if sp.EvalEvery == 0 {
		sp.EvalEvery = 25
	}
	err := sp.Run(jobCtx, nets.tac, nets.dip)
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return nil // the job was cancelled from the UI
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
	if nets.learn {
		opt.Tactics, opt.Diplomacy = nets.tac, nets.dip
	} else { // play the current networks without changing them
		opt.Tactics, opt.Diplomacy = learner.NewTrainer(nets.tac.Spec, nets.tac.Snapshot(), learner.Config{}),
			learner.NewTrainer(nets.dip.Spec, nets.dip.Snapshot(), learner.Config{})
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
		if s.JobCancelled(ctx, j.ID) {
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

// netsFile moves trained networks between databases (train on a big cloud
// machine, play at home): export writes both models' latest networks;
// import stores them as each model's next version.
func netsFile(ctx context.Context, s *pgstore.Store, export, imp string) error {
	models := []learner.Spec{learner.TacticsSpec(), diplomat.DiplomacySpec()}
	if export != "" {
		out := map[string]*learner.Net{}
		for _, m := range models {
			n, err := s.LatestNet(ctx, m.Model)
			if err != nil {
				return err
			}
			if n == nil {
				return fmt.Errorf("no %s network stored yet", m.Model)
			}
			out[m.Model] = n
		}
		b, _ := json.Marshal(out)
		if err := os.WriteFile(export, b, 0o644); err != nil {
			return err
		}
		log.Printf("wrote tactics v%d and diplomacy v%d (%d games trained) to %s",
			out["tactics"].Version, out["diplomacy"].Version, out["tactics"].Games, export)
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
		if n == nil || !n.Compatible(m) {
			return fmt.Errorf("%s: no compatible %s network in the file", imp, m.Model)
		}
		v, err := s.LatestVersion(ctx, m.Model)
		if err != nil {
			return err
		}
		n.Model, n.Version = m.Model, max(v, n.Version)+1
		if err := s.SaveNet(ctx, n, 0, 0, &learner.Metrics{Model: m.Model, Version: n.Version, Games: n.Games}); err != nil {
			return err
		}
		log.Printf("stored %s as v%d (%d games trained)", m.Model, n.Version, n.Games)
	}
	return nil
}
