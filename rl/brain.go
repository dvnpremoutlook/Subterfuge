// Package rl is live reinforcement learning for the LLM diplomat.
//
// At each diplomacy decision the Brain samples a group of candidate decisions
// from the model, scores every candidate by counterfactual rollouts (the real
// engine, copied at this moment, played to the end with fast scripted stand-ins
// for every seat), plays the best candidate, and records the group. A GRPO
// trainer (python/rl) then pushes the model toward candidates that beat their
// group's average. All candidates of a group are scored on the same rollout
// seeds, so reward differences come from the decisions, not from luck.
package rl

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"runtime"
	"sync"
	"time"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/policy"
)

// Config sets the group size and how hard each candidate is evaluated.
type Config struct {
	Group    int     `json:"group"`    // candidates sampled per decision (default 4)
	Rollouts int     `json:"rollouts"` // playouts per candidate (default 4)
	Temp     float64 `json:"temp"`     // sampling temperature (default 1.0)
	Workers  int     `json:"-"`        // parallel playouts (default: CPUs)
}

func (c Config) withDefaults() Config {
	if c.Group < 2 {
		c.Group = 4
	}
	if c.Rollouts < 1 {
		c.Rollouts = 4
	}
	if c.Temp <= 0 {
		c.Temp = 1.0
	}
	if c.Workers < 1 {
		c.Workers = runtime.NumCPU()
	}
	return c
}

// Scored is a candidate with its reward.
type Scored struct {
	diplomat.Candidate
	Reward  float64   `json:"reward"`
	Rewards []float64 `json:"rewards,omitempty"` // one per playout
}

// Group is one decision's candidates, the unit GRPO trains on.
type Group struct {
	Seat       int             `json:"seat"`
	T          float64         `json:"t"`
	Agent      string          `json:"agent"`
	Version    string          `json:"version"`
	Prompt     json.RawMessage `json:"prompt"`
	Candidates []Scored        `json:"candidates"`
	Chosen     int             `json:"chosen"`
	Mean       float64         `json:"mean"`
	Std        float64         `json:"std"`
}

// InvalidReward is given to a candidate the game could not use (unparseable
// JSON). It sits just below the worst possible game score, so the trainer
// learns to answer in the right format without that dominating.
const InvalidReward = -0.1

// Brain is an RL-sampling diplomat brain. Attach the live game before play.
type Brain struct {
	LLM     *diplomat.LLM
	Cfg     Config
	Agent   string // seat identity, e.g. "llm-strategist@v2"
	Version string
	// StandIn builds the fast scripted bot that plays a seat in playouts.
	StandIn func(seatName string) engine.Bot

	game   *engine.Game
	mu     sync.Mutex
	groups []Group
}

func (b *Brain) Name() string { return "rl-" + b.LLM.Name() }

// AttachGame gives the brain the live game to copy for playouts.
func (b *Brain) AttachGame(g *engine.Game) { b.game = g }

// TakeGroups returns the groups recorded since the last call.
func (b *Brain) TakeGroups() []Group {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.groups
	b.groups = nil
	return out
}

// Decide samples, scores and returns the best candidate.
func (b *Brain) Decide(s *diplomat.Situation) (*diplomat.Decision, *history.Turn, error) {
	if b.game == nil {
		return b.LLM.Decide(s) // no game attached: plain LLM play
	}
	cfg := b.Cfg.withDefaults()
	start := time.Now()
	cands := make([]diplomat.Candidate, cfg.Group)
	var wg sync.WaitGroup
	for i := range cands {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cands[i] = b.LLM.Sample(s, cfg.Temp)
		}(i)
	}
	wg.Wait()

	g := Group{Seat: s.Me, T: s.T, Agent: b.Agent, Version: b.Version, Chosen: -1}
	turn := &history.Turn{Seat: s.Me, T: s.T, Brain: b.Name(), Requests: len(cands)}
	var valid []int
	for i, c := range cands {
		if g.Prompt == nil {
			g.Prompt = c.Prompt
		}
		turn.PromptTokens += c.PromptTokens
		turn.CompletionTokens += c.CompletionTokens
		turn.CachedTokens += c.CachedTokens
		if c.Decision != nil {
			valid = append(valid, i)
		}
	}
	if len(valid) == 0 {
		turn.LatencyMs = time.Since(start).Milliseconds()
		turn.Prompt = g.Prompt
		turn.Error = "no usable candidate: " + cands[0].Err
		return nil, turn, errors.New(turn.Error)
	}
	rewards := b.score(s.Me, cands, valid, cfg)
	g.Candidates = make([]Scored, len(cands))
	for i, c := range cands {
		g.Candidates[i] = Scored{Candidate: c, Reward: InvalidReward}
		if rewards[i] != nil {
			g.Candidates[i].Rewards = rewards[i]
			g.Candidates[i].Reward = mean(rewards[i])
		}
	}
	for _, i := range valid {
		if g.Chosen < 0 || g.Candidates[i].Reward > g.Candidates[g.Chosen].Reward {
			g.Chosen = i
		}
	}
	var rs []float64
	for _, c := range g.Candidates {
		rs = append(rs, c.Reward)
	}
	g.Mean, g.Std = mean(rs), stddev(rs)
	b.mu.Lock()
	b.groups = append(b.groups, g)
	b.mu.Unlock()

	best := cands[g.Chosen]
	turn.Prompt, turn.Response = g.Prompt, best.Text
	turn.Decision, _ = json.Marshal(best.Decision)
	turn.LatencyMs = time.Since(start).Milliseconds()
	return best.Decision, turn, nil
}

// score plays every valid candidate cfg.Rollouts times to the end of the
// game. Playout r uses the same seed for every candidate.
func (b *Brain) score(me int, cands []diplomat.Candidate, valid []int, cfg Config) [][]float64 {
	out := make([][]float64, len(cands))
	for _, i := range valid {
		out[i] = make([]float64, cfg.Rollouts)
	}
	type job struct{ i, r int }
	jobs := make(chan job)
	var wg sync.WaitGroup
	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				out[j.i][j.r] = b.playout(me, cands[j.i].Decision, b.seed(j.r))
			}
		}()
	}
	for _, i := range valid {
		for r := 0; r < cfg.Rollouts; r++ {
			jobs <- job{i, r}
		}
	}
	close(jobs)
	wg.Wait()
	return out
}

func (b *Brain) seed(r int) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d/%.3f/%d", b.game.Seed, b.game.T, r)
	return int64(h.Sum64() >> 1)
}

// playout copies the live game, has my seat open with decision d and play on
// as its scripted persona, plays everyone else as scripted stand-ins, and
// returns my final score.
func (b *Brain) playout(me int, d *diplomat.Decision, seed int64) float64 {
	g := b.game
	bots := make([]engine.Bot, len(g.Players))
	for p, pl := range g.Players {
		bots[p] = b.StandIn(pl.Name)
	}
	if a, ok := bots[me].(*diplomat.Agent); ok {
		a.Brain = &forced{first: d, then: a.Brain}
	}
	c := g.Clone(seed, bots)
	r := c.Run()
	return policy.Score(r, me, c.Cfg.VictoryOre)
}

// forced returns a fixed decision on its first turn, then defers to another brain.
type forced struct {
	first *diplomat.Decision
	then  diplomat.Brain
	used  bool
}

func (f *forced) Name() string { return "forced" }

func (f *forced) Decide(s *diplomat.Situation) (*diplomat.Decision, *history.Turn, error) {
	if !f.used {
		f.used = true
		return f.first, nil, nil
	}
	return f.then.Decide(s)
}

// Seed lets the agent reseed the inner scripted brain.
func (f *forced) Seed(seed int64) {
	if s, ok := f.then.(interface{ Seed(int64) }); ok {
		s.Seed(seed)
	}
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func stddev(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	m, s := mean(xs), 0.0
	for _, x := range xs {
		s += (x - m) * (x - m)
	}
	return math.Sqrt(s / float64(len(xs)))
}
