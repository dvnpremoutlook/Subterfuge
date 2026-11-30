package arena

import (
	"context"
	"math/rand"
	"runtime"
	"sync"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/learner"
	"tidebound/policy"
)

// SelfPlay trains the two networks with fast games: no LLM, no scripted
// players and nothing recorded, so thousands of games an hour on the CPU.
// Every seat is agent-1 … agent-10 with its persona, played by
//
//   - the current networks (about 80% of seats; their decisions train them), or
//   - a past version from the league (about 20%, once there is one), so the
//     current networks can't win by exploiting only themselves.
//
// Games for the next update are played while the current one is learned
// from. Reputations come from the last few hundred training games, so pacts
// and betrayals have consequences there too. Every EvalEvery updates the
// loop plays evaluation games with the networks playing their best choices.
type SelfPlay struct {
	Games       int // training games to play
	Parallel    int // games at once (default: CPUs)
	Batch       int // games per update (default 16)
	LeagueEvery int // updates between league snapshots (default 10)
	LeagueSize  int // past versions kept (default 8)
	EvalEvery   int // updates between evaluations (default 25; 0 = never)
	EvalGames   int // games per evaluation (default 24)
	Seed        int64
	Cfg         *engine.Config // nil = default rules

	// OnUpdate is called after each update (with the evaluation when one
	// ran); OnGame after each training game. Errors stop the loop.
	OnUpdate func(u []Update, eval map[string]float64) error
	OnGame   func(done int) error
}

func (sp *SelfPlay) defaults() {
	if sp.Parallel <= 0 {
		sp.Parallel = runtime.NumCPU()
	}
	if sp.Batch <= 0 {
		sp.Batch = 16
	}
	if sp.LeagueEvery <= 0 {
		sp.LeagueEvery = 10
	}
	if sp.LeagueSize <= 0 {
		sp.LeagueSize = 8
	}
	if sp.EvalGames <= 0 {
		sp.EvalGames = 24
	}
}

type netPair struct{ tac, dip *learner.Net }

// rolling keeps reputations over the last few hundred games.
type rolling struct {
	mu   sync.Mutex
	recs []*history.Record
	prof map[string]history.Profile
}

func (r *rolling) add(rec *history.Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs = append(r.recs, rec)
	if len(r.recs) > 300 {
		r.recs = r.recs[len(r.recs)-300:]
	}
}

func (r *rolling) refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prof = map[string]history.Profile{}
	for k, v := range history.Profiles(r.recs) {
		r.prof[k] = *v
	}
}

type profiles map[string]history.Profile

func (p profiles) Profile(agent string) history.Profile {
	if v, ok := p[agent]; ok {
		return v
	}
	return history.Profile{Agent: agent, Reliability: 0.5, BetrayRate: 0.5}
}
func (p profiles) Lessons(string, int) []string { return nil }

func (r *rolling) snapshot() profiles {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := profiles{}
	for k, v := range r.prof {
		out[k] = v
	}
	return out
}

// seat kinds in a game
const (
	seatCurrent = iota
	seatLeague
	seatStart // a fresh, untrained network (evaluation only)
	seatPast  // the oldest league version (evaluation only)
)

// buildSeats makes agent-1 … agent-N seats of the given kinds.
func buildSeats(kinds []int, cur, start netPair, league []netPair, mem diplomat.ProfileSource, rng *rand.Rand,
	seed int64, greedy bool) []engine.Bot {
	var seats []engine.Bot
	for i, k := range kinds {
		name := AgentNames()[i%Agents]
		persona := AgentPersona(name)
		a := diplomat.NewAgent(name, persona, diplomat.NewNetBrain(persona, nil), policy.New(policy.DefaultGenome()), nil, mem)
		a.SelfMade = true
		nets := cur
		switch k {
		case seatLeague:
			nets = league[rng.Intn(len(league))]
		case seatStart:
			nets = start
		case seatPast:
			nets = league[0]
		}
		AttachNets(a, nets.tac, nets.dip, seed*31+int64(i), k == seatCurrent && !greedy)
		if greedy {
			setGreedy(a)
		}
		seats = append(seats, a)
	}
	return seats
}

func setGreedy(a *diplomat.Agent) {
	if p, ok := a.Tactics.(*policy.Policy); ok {
		if s, ok := p.Learner.(*learner.Sampler); ok {
			s.Greedy = true
		}
	}
	if nb := netBrain(a); nb != nil {
		if s, ok := nb.Net.(*learner.Sampler); ok {
			s.Greedy = true
		}
	}
}

type played struct {
	g     *engine.Game
	seats []engine.Bot
	kinds []int
}

func (sp *SelfPlay) play(kinds []int, cur, start netPair, league []netPair, mem diplomat.ProfileSource, seed int64,
	greedy bool) played {
	rng := rand.New(rand.NewSource(seed))
	seats := buildSeats(kinds, cur, start, league, mem, rng, seed, greedy)
	var cfg *engine.Config
	if sp.Cfg != nil {
		c := *sp.Cfg
		cfg = &c
	}
	g := engine.New(seats, seed, cfg, AgentNames()[:len(kinds)])
	g.Run()
	return played{g, seats, kinds}
}

// Run plays the training games and updates the trainers in place.
func (sp *SelfPlay) Run(ctx context.Context, tac, dip *learner.Trainer) error {
	sp.defaults()
	mem := &rolling{}
	start := netPair{learner.New(learner.TacticsSpec(), 1), learner.New(diplomat.DiplomacySpec(), 1)}
	var (
		leagueMu sync.Mutex
		league   []netPair
	)
	leagueNow := func() []netPair {
		leagueMu.Lock()
		defer leagueMu.Unlock()
		return append([]netPair(nil), league...)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// producer: plays batches of games with the networks as they are when
	// the batch starts, one batch ahead of the learning below
	batches := make(chan []played, 1)
	go func() {
		defer close(batches)
		for scheduled := 0; scheduled < sp.Games && ctx.Err() == nil; {
			n := min(sp.Batch, sp.Games-scheduled)
			cur := netPair{tac.Snapshot(), dip.Snapshot()}
			lg := leagueNow()
			snap := mem.snapshot()
			results := make([]played, n)
			var wg sync.WaitGroup
			jobs := make(chan int)
			for w := 0; w < min(sp.Parallel, n); w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := range jobs {
						seed := sp.Seed*1_000_003 + int64(scheduled+i)
						krng := rand.New(rand.NewSource(seed))
						kinds := make([]int, Agents)
						for s := range kinds {
							if len(lg) > 0 && krng.Float64() < 0.2 {
								kinds[s] = seatLeague
							}
						}
						results[i] = sp.play(kinds, cur, start, lg, snap, seed, false)
					}
				}()
			}
			for i := 0; i < n; i++ {
				jobs <- i
			}
			close(jobs)
			wg.Wait()
			scheduled += n
			select {
			case batches <- results:
			case <-ctx.Done():
				return
			}
		}
	}()

	rng := rand.New(rand.NewSource(sp.Seed))
	updates, done := 0, 0
	for results := range batches {
		var tg, dg []learner.Game
		for _, p := range results {
			t, d := LearnGames(p.g, p.seats)
			tg, dg = append(tg, t), append(dg, d)
			mem.add(history.FromGame(p.g, Seats(p.g)))
			done++
			if sp.OnGame != nil {
				if err := sp.OnGame(done); err != nil {
					return err
				}
			}
		}
		mem.refresh()
		var tm, dm learner.Metrics
		var tn, dn *learner.Net
		var wg sync.WaitGroup // the two models learn at the same time
		wg.Add(2)
		go func() { defer wg.Done(); tm, tn = tac.Learn(tg) }()
		go func() { defer wg.Done(); dm, dn = dip.Learn(dg) }()
		wg.Wait()
		updates++
		if updates%sp.LeagueEvery == 0 {
			leagueMu.Lock()
			league = append(league, netPair{tn, dn})
			if len(league) > sp.LeagueSize {
				league = league[1:]
			}
			leagueMu.Unlock()
		}
		var eval map[string]float64
		if sp.EvalEvery > 0 && updates%sp.EvalEvery == 0 {
			eval = sp.Evaluate(ctx, netPair{tn, dn}, start, leagueNow(), mem.snapshot(), rng.Int63())
			tm.Eval, dm.Eval = eval, eval
		}
		if sp.OnUpdate != nil {
			if err := sp.OnUpdate([]Update{{tm, tn}, {dm, dn}}, eval); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// Evaluate plays the networks (best choices, no exploration) in half the
// seats against two fixed opponents and reports their share of wins and
// score: the untrained networks ("start") and the oldest version in the
// league ("past", some hundreds of games back). 1/2 is even; above it the
// current networks are better. It also counts pacts and betrayals.
func (sp *SelfPlay) Evaluate(ctx context.Context, cur, start netPair, league []netPair, mem diplomat.ProfileSource, seed int64) map[string]float64 {
	sp.defaults()
	out := map[string]float64{}
	opps := []struct {
		name string
		kind int
	}{{"start", seatStart}}
	if len(league) > 0 {
		opps = append(opps, struct {
			name string
			kind int
		}{"past", seatPast})
	}
	allGames, breaks, pacts := 0.0, 0.0, 0.0
	for _, opp := range opps {
		n := sp.EvalGames
		res := make([]played, n)
		var wg sync.WaitGroup
		jobs := make(chan int)
		for w := 0; w < min(sp.Parallel, n); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					kinds := make([]int, Agents)
					for s := range kinds {
						kinds[s] = seatCurrent
						if (s+i)%2 == 1 { // alternate who sits where
							kinds[s] = opp.kind
						}
					}
					res[i] = sp.play(kinds, cur, start, league, mem, seed+int64(i), true)
				}
			}()
		}
		for i := 0; i < n && ctx.Err() == nil; i++ {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		wins, games, scoreCur, scoreOpp, nCur, nOpp := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
		for _, p := range res {
			if p.g == nil || p.g.Result == nil {
				continue
			}
			games++
			for s, k := range p.kinds {
				sc := policy.Score(p.g.Result, s, p.g.Cfg.VictoryOre)
				if k == seatCurrent {
					scoreCur += sc
					nCur++
					if p.g.Result.Winner == s {
						wins++
					}
				} else {
					scoreOpp += sc
					nOpp++
				}
			}
			for _, k := range p.g.Pacts {
				if k.Status == engine.PactBroken && p.kinds[k.BrokenBy] == seatCurrent {
					breaks++
				}
				if k.Status == engine.PactActive || k.Status == engine.PactEnded || k.Status == engine.PactBroken {
					pacts++
				}
			}
		}
		if games == 0 {
			continue
		}
		allGames += games
		out["win_vs_"+opp.name] = wins / games
		if nCur > 0 && nOpp > 0 && scoreCur+scoreOpp > 0 {
			out["score_vs_"+opp.name] = (scoreCur / nCur) / (scoreCur/nCur + scoreOpp/nOpp)
		}
	}
	out["eval_games"] = float64(sp.EvalGames) // per opponent, for the margin of error
	if allGames > 0 {
		out["betrayals_per_game"] = breaks / allGames
		out["pacts_per_game"] = pacts / allGames
	}
	return out
}
