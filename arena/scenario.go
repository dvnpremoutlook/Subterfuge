package arena

// Scenario-start training games (the scenario-start PPO experiment). A
// scenario is a real mid-game position of an ordinary self-play game: the
// source game is played by a fixed lineup (the experiment's start networks,
// sampling at temperature 1, no reputations), deterministic given its seed.
// A scenario game replays its source game from the start up to the
// scenario's hour, checks the state there against the hash recorded when
// the pool was built, then hands every seat to the networks the normal
// training schedule gives it (current, league or fixed), reseeds every
// random stream and plays on to the normal end. Every agent keeps its whole
// state (memory, relations, pending orders, crew committed), since it is the
// same agent object; only its networks change. Decisions made before the
// restart are not recorded (the source networks' samplers never record), so
// only decisions sampled by the current networks after it reach PPO, judged
// by the ordinary finishing-place reward.
//
// Edited (enhanced or extreme) puzzle positions can't be used: an edited
// engine state has no agent state that goes with it, so they stay
// evaluation-only. Pools are natural positions only.

import (
	"context"
	"fmt"
	"math/rand"
	"runtime"
	"sync"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
)

// Scenario is one restart position.
type Scenario struct {
	Source int64   `json:"source"` // source game seed
	Hour   float64 `json:"hour"`   // restart at the first step boundary at or after this hour
	Hash   string  `json:"hash"`   // state hash there
	Third  int     `json:"third"`  // which third of its source game (0 early, 1 middle, 2 late)
	Frac   float64 `json:"frac"`   // hour / source game length (pool design only, never a policy input)
}

// ScenarioPool is a set of replay-verified restart positions.
type ScenarioPool struct {
	Lineup    string     `json:"lineup"` // source networks (Lineup.Hash)
	Seed      int64      `json:"seed"`
	Sources   int        `json:"sources"` // source games played
	Scenarios []Scenario `json:"scenarios"`
	// Quota is per third of a source game (one each), Realised how many
	// were found; NoCandidate counts thirds with no qualifying hour,
	// Rejected scenarios whose replay didn't reproduce the hash.
	Quota       [3]int `json:"quota"`
	Realised    [3]int `json:"realised"`
	NoCandidate [3]int `json:"no_candidate"`
	Rejected    int    `json:"rejected"`
	Mix         string `json:"mix"` // "natural 100%" (edited positions aren't playable starts)

	l   Lineup
	cfg *engine.Config
}

// ScenarioEveryH is how often (game hours) a source game is looked at for
// restart candidates.
const ScenarioEveryH = 6

// ScenarioSeed is source game i of a pool: a seed range of its own, apart
// from training (Seed·1,000,003 + i) and benchmark seeds.
func ScenarioSeed(seed int64, i int) int64 { return 7_700_000_000_000 + seed*1_000_003 + int64(i) }

// scenarioRich reports whether a position is a useful restart: the game is
// on with at least three seats alive, some seat holds a free specialist,
// and some ship is at sea toward a port another seat owns (a threat, a
// timing or a defence question). Captures aren't required: holding,
// defending, moving or saving specialists may be the better play there.
func scenarioRich(g *engine.Game) bool {
	if g.Result != nil {
		return false
	}
	alive := 0
	for _, p := range g.Players {
		if p.Alive {
			alive++
		}
	}
	if alive < 3 {
		return false
	}
	spec := false
	free := func(list []*engine.Specialist) {
		for _, s := range list {
			if s.Free() && s.Owner >= 0 && s.Owner < len(g.Players) && g.Players[s.Owner].Alive {
				spec = true
			}
		}
	}
	for _, p := range g.Ports {
		free(p.Specs)
	}
	for _, s := range g.Ships {
		free(s.Specs)
	}
	if !spec {
		return false
	}
	owner := map[int]int{}
	for _, p := range g.Ports {
		owner[p.ID] = p.Owner
	}
	for _, s := range g.Ships {
		if o, ok := owner[s.TargetPort]; ok && s.TargetPort != engine.None && o != s.Owner && o != engine.None {
			return true
		}
	}
	return false
}

// sourceGame starts source game seed with lineup l's networks.
func sourceGame(l Lineup, cfg *engine.Config, seed int64) (*engine.Game, []engine.Bot) {
	bots := CVSeats(l, seed)
	var c *engine.Config
	if cfg != nil {
		cc := *cfg
		c = &cc
	}
	return engine.New(bots, seed, c, AgentNames()), bots
}

// BuildScenarioPool plays n source games with lineup l and keeps up to one
// qualifying restart hour per third of each game (between 10% and 90% of
// its length), drawn uniformly with a seeded draw. Every kept scenario is
// then replayed from the start and must reproduce its hash; those that
// don't are rejected and counted.
func BuildScenarioPool(ctx context.Context, l Lineup, cfg *engine.Config, n int, seed int64, parallel int) (*ScenarioPool, error) {
	if parallel <= 0 {
		parallel = runtime.NumCPU()
	}
	type found struct {
		picks    []Scenario
		none     [3]bool
		rejected int
	}
	res := make([]found, n)
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < min(parallel, max(n, 1)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				src := ScenarioSeed(seed, i)
				g, _ := sourceGame(l, cfg, src)
				type cand struct {
					h    float64
					hash string
				}
				var cands []cand
				next := float64(ScenarioEveryH)
				for g.Result == nil {
					g.Step()
					if g.T+1e-9 >= next {
						next += ScenarioEveryH
						if scenarioRich(g) {
							cands = append(cands, cand{g.T, g.StateHash()})
						}
					}
				}
				length := g.Result.Hours
				rng := rand.New(rand.NewSource(src ^ 0x5ce7a))
				var f found
				for third := 0; third < 3; third++ {
					lo, hi := length*(0.1+0.8*float64(third)/3), length*(0.1+0.8*float64(third+1)/3)
					var in []cand
					for _, c := range cands {
						if c.h >= lo && c.h < hi {
							in = append(in, c)
						}
					}
					if len(in) == 0 {
						f.none[third] = true
						continue
					}
					c := in[rng.Intn(len(in))]
					f.picks = append(f.picks, Scenario{Source: src, Hour: c.h, Hash: c.hash, Third: third, Frac: c.h / length})
				}
				// verify: an independent replay reproduces every kept position
				if len(f.picks) > 0 {
					g2, _ := sourceGame(l, cfg, src)
					var ok []Scenario
					k := 0
					for g2.Result == nil && k < len(f.picks) {
						g2.Step()
						for k < len(f.picks) && g2.T+1e-9 >= f.picks[k].Hour {
							if g2.T == f.picks[k].Hour && g2.StateHash() == f.picks[k].Hash {
								ok = append(ok, f.picks[k])
							} else {
								f.rejected++
							}
							k++
						}
					}
					f.rejected += len(f.picks) - k
					f.picks = ok
				}
				res[i] = f
			}
		}()
	}
	for i := 0; i < n && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := &ScenarioPool{Lineup: l.Hash(), Seed: seed, Sources: n, Mix: "natural 100%", l: l, cfg: cfg}
	for _, f := range res {
		for t := 0; t < 3; t++ {
			p.Quota[t]++
			if f.none[t] {
				p.NoCandidate[t]++
			}
		}
		for _, s := range f.picks {
			p.Realised[s.Third]++
		}
		p.Scenarios = append(p.Scenarios, f.picks...)
		p.Rejected += f.rejected
	}
	if len(p.Scenarios) == 0 {
		return nil, fmt.Errorf("scenario pool: none of %d source games had a qualifying position", n)
	}
	return p, nil
}

// RestoreScenario replays scenario sc's source game up to its hour and
// checks the state there. The bots are the source game's agents, still
// playing the source networks: give them their training networks
// (StartScenario) before stepping on.
func (p *ScenarioPool) RestoreScenario(sc Scenario) (*engine.Game, []engine.Bot, error) {
	g, bots := sourceGame(p.l, p.cfg, sc.Source)
	for g.Result == nil && g.T+1e-9 < sc.Hour {
		g.Step()
	}
	if g.Result != nil || g.T != sc.Hour {
		return nil, nil, fmt.Errorf("scenario %d@%.1fh: the game reached %.1fh", sc.Source, sc.Hour, g.T)
	}
	if h := g.StateHash(); h != sc.Hash {
		return nil, nil, fmt.Errorf("scenario %d@%.1fh: state %s, want %s", sc.Source, sc.Hour, h, sc.Hash)
	}
	return g, bots, nil
}

// handOver gives a restored agent its training networks: fresh samplers
// (recording only if record) and the training reputations. Its persona,
// memory of the game, relations and pending orders stay as they were.
func handOver(a *diplomat.Agent, n netPair, seed int64, record bool, mem diplomat.ProfileSource) {
	AttachNets(a, n.tac, n.dip, seed, record)
	a.Memory = mem
	if p := TacticsOf(a); p != nil {
		p.Force = nil
	}
}

// playScenario plays one scenario-start training game: seats of the given
// kinds with the networks the normal schedule gives them, from scenario sc.
func (sp *SelfPlay) playScenario(kinds []int, cur nets, league []nets, mem diplomat.ProfileSource, seed int64, sc Scenario) (played, error) {
	g, bots, err := sp.Scenarios.RestoreScenario(sc)
	if err != nil {
		return played{}, err
	}
	rng := rand.New(rand.NewSource(seed)) // the league draws, as buildSeats makes them
	out := played{seats: bots, kinds: kinds, scenario: sc.Hour}
	for i, k := range kinds {
		name := AgentNames()[i%Agents]
		n := cur[name]
		switch {
		case k == seatLeague:
			n = league[rng.Intn(len(league))][name]
		case k >= seatFixed:
			n = sp.fixed[k-seatFixed][name]
		}
		a := bots[i].(*diplomat.Agent)
		handOver(a, n, seed*31+int64(i), k == seatCurrent, mem)
		if k == seatCurrent {
			if p := TacticsOf(a); p != nil {
				if smp, ok := samplerOf(p); ok {
					watchAttacks(p, smp, &out.diag)
					out.diagN++
				}
			}
		}
	}
	g.Reseed(seed ^ 0x7e5eed)
	g.Run()
	out.g = g
	return out, nil
}

func samplerOf(p *policy.Policy) (*learner.Sampler, bool) {
	s, ok := p.Learner.(*learner.Sampler)
	return s, ok
}
