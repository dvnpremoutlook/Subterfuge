// Package history stores finished games and turns them into opponent
// profiles (how reliable each agent is as a partner) and lessons that
// agents read before deciding.
//
// Agents are identified by their seat name, which is their agent type (for
// example "llm-opportunist"), so a profile accumulates across every game
// that type has played. Records are written with the full, unfogged event
// log; profiles are therefore a public reputation, as if every game's
// diplomacy were published afterwards.
package history

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"tidebound/engine"
)

// Seat describes who played a seat.
type Seat struct {
	Seat  int    `json:"seat"`
	Agent string `json:"agent"` // identity used for profiles
	Kind  string `json:"kind"`  // "bot", "scripted", "llm"
}

// Breach is one broken pact.
type Breach struct {
	Pact    int     `json:"pact"`
	T       float64 `json:"t"`
	By      int     `json:"by"`
	Against int     `json:"against"`
}

// Turn is one diplomacy decision, kept for analysis and fine-tuning data.
type Turn struct {
	Seat     int             `json:"seat"`
	T        float64         `json:"t"`
	Brain    string          `json:"brain"`
	Prompt   json.RawMessage `json:"prompt,omitempty"`   // chat messages sent to an LLM
	Response string          `json:"response,omitempty"` // raw model output
	Decision json.RawMessage `json:"decision,omitempty"`
	Error    string          `json:"error,omitempty"`
	Fallback bool            `json:"fallback,omitempty"` // a scripted brain stood in

	// LLM usage for the whole turn, summed over its requests, as reported
	// by the server (zero for scripted brains).
	PromptTokens     int   `json:"prompt_tokens,omitempty"`
	CompletionTokens int   `json:"completion_tokens,omitempty"` // includes reasoning
	CachedTokens     int   `json:"cached_tokens,omitempty"`     // prompt tokens served from the server's cache
	Requests         int   `json:"requests,omitempty"`
	LatencyMs        int64 `json:"latency_ms,omitempty"`
}

// Record is one finished game.
type Record struct {
	ID          string             `json:"id"`
	Played      time.Time          `json:"played"`
	Seed        int64              `json:"seed"`
	Seats       []Seat             `json:"seats"`
	Result      *engine.Result     `json:"result"`
	Messages    []engine.Message   `json:"messages"`
	Pacts       []engine.Pact      `json:"pacts"`
	Breaches    []Breach           `json:"breaches"`
	Turns       []Turn             `json:"turns,omitempty"`
	Reflections map[string]string  `json:"reflections,omitempty"` // agent -> lesson it wrote
	Identities  map[string]string  `json:"identities,omitempty"`  // self-made agent -> rewritten identity
	Config      *engine.Config     `json:"config,omitempty"`
	Extra       map[string]float64 `json:"extra,omitempty"`
}

// FromGame builds a record from a finished game.
func FromGame(g *engine.Game, seats []Seat) *Record {
	r := &Record{ID: fmt.Sprintf("%d-%d", g.Seed, time.Now().UnixNano()), Played: time.Now().UTC(),
		Seed: g.Seed, Seats: seats, Result: g.Result, Config: g.Cfg, Reflections: map[string]string{}}
	for _, m := range g.Messages {
		r.Messages = append(r.Messages, *m)
	}
	for _, k := range g.Pacts {
		r.Pacts = append(r.Pacts, *k)
	}
	for _, e := range g.Events {
		if e["type"] == "pact_broken" {
			r.Breaches = append(r.Breaches, Breach{Pact: e["pact"].(int), T: e["t"].(float64),
				By: e["by"].(int), Against: e["against"].(int)})
		}
	}
	return r
}

// Agent returns the identity in a seat.
func (r *Record) Agent(seat int) string {
	for _, s := range r.Seats {
		if s.Seat == seat {
			return s.Agent
		}
	}
	return fmt.Sprintf("seat%d", seat)
}

// Profile summarises how an agent has behaved across games.
type Profile struct {
	Agent        string  `json:"agent"`
	Games        int     `json:"games"`
	Wins         int     `json:"wins"`
	Proposed     int     `json:"pacts_proposed"`
	Accepted     int     `json:"pacts_accepted"` // proposals by others it accepted
	Refused      int     `json:"pacts_refused"`
	Kept         int     `json:"pacts_kept"`   // active pacts that ended without it breaking them
	Broken       int     `json:"pacts_broken"` // pacts it broke
	Withdrawn    int     `json:"pacts_withdrawn"`
	BetrayedBy   int     `json:"times_betrayed"`
	MeanBreachH  float64 `json:"mean_breach_h"` // when in the game it breaks pacts (0 if never)
	Messages     int     `json:"messages_sent"`
	Reliability  float64 `json:"reliability"` // per pact: (kept+1)/(kept+broken+2)
	BreakGames   int     `json:"games_with_breach"`
	BetrayRate   float64 `json:"betray_rate"` // per game: (games with a breach+1)/(games+2); the better trust signal
	WinRate      float64 `json:"win_rate"`
	LastSeenGame string  `json:"last_game,omitempty"`
}

// Profiles computes a profile for every agent in records (oldest first).
func Profiles(records []*Record) map[string]*Profile {
	out := map[string]*Profile{}
	nBreach := map[string]int{}
	get := func(a string) *Profile {
		p := out[a]
		if p == nil {
			p = &Profile{Agent: a}
			out[a] = p
		}
		return p
	}
	for _, r := range records {
		for _, s := range r.Seats {
			p := get(s.Agent)
			p.Games++
			p.LastSeenGame = r.ID
			if r.Result != nil && r.Result.Winner == s.Seat {
				p.Wins++
			}
		}
		for _, m := range r.Messages {
			get(r.Agent(m.From)).Messages++
		}
		for _, k := range r.Pacts {
			a, b := get(r.Agent(k.A)), get(r.Agent(k.B))
			a.Proposed++
			switch k.Status {
			case engine.PactRejected:
				b.Refused++
			case engine.PactActive, engine.PactEnded, engine.PactBroken:
				b.Accepted++
			}
			if k.Withdrawn != engine.None {
				get(r.Agent(k.Withdrawn)).Withdrawn++
			}
			switch k.Status {
			case engine.PactEnded, engine.PactActive: // active = still standing at game end
				a.Kept++
				b.Kept++
			case engine.PactBroken:
				get(r.Agent(k.BrokenBy)).Broken++
				victim := get(r.Agent(k.Other(k.BrokenBy)))
				victim.BetrayedBy++
				victim.Kept++
			}
		}
		breakers := map[string]bool{}
		for _, b := range r.Breaches {
			breakers[r.Agent(b.By)] = true
		}
		for a := range breakers {
			get(a).BreakGames++
		}
		for _, b := range r.Breaches {
			p := get(r.Agent(b.By))
			nBreach[p.Agent]++
			p.MeanBreachH += (b.T - p.MeanBreachH) / float64(nBreach[p.Agent]) // running mean
		}
	}
	for _, p := range out {
		p.Reliability = float64(p.Kept+1) / float64(p.Kept+p.Broken+2)
		p.BetrayRate = math.Round(float64(p.BreakGames+1)/float64(p.Games+2)*1000) / 1000
		if p.Games > 0 {
			p.WinRate = float64(p.Wins) / float64(p.Games)
		}
		p.MeanBreachH = math.Round(p.MeanBreachH*10) / 10
		p.Reliability = math.Round(p.Reliability*1000) / 1000
		p.WinRate = math.Round(p.WinRate*1000) / 1000
	}
	return out
}

// Lessons returns up to n most recent reflections written by agent.
func Lessons(records []*Record, agent string, n int) []string {
	var out []string
	for i := len(records) - 1; i >= 0 && len(out) < n; i-- {
		if s := records[i].Reflections[agent]; s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Store is an append-only JSONL file of records, with profiles kept current.
type Store struct {
	mu       sync.Mutex
	path     string
	records  []*Record
	profiles map[string]*Profile
}

// Open loads (or creates) dir/games.jsonl. An empty dir means in-memory only.
func Open(dir string) (*Store, error) {
	s := &Store{profiles: map[string]*Profile{}}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s.path = filepath.Join(dir, "games.jsonl")
	f, err := os.Open(s.path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<30)
	line := 0
	for sc.Scan() {
		line++
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", s.path, line, err)
		}
		s.records = append(s.records, &r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	s.profiles = Profiles(s.records)
	return s, nil
}

// Append saves a record and refreshes profiles.
func (s *Store) Append(r *Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	s.records = append(s.records, r)
	s.profiles = Profiles(s.records)
	return nil
}

// Profile returns a copy of an agent's profile (zero games if unknown).
func (s *Store) Profile(agent string) Profile {
	if s == nil {
		return Profile{Agent: agent, Reliability: 0.5, BetrayRate: 0.5}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.profiles[agent]; p != nil {
		return *p
	}
	return Profile{Agent: agent, Reliability: 0.5, BetrayRate: 0.5}
}

// AllProfiles returns every profile sorted by agent.
func (s *Store) AllProfiles() []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Profile
	for _, p := range s.profiles {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}

// Lessons returns an agent's most recent lessons.
func (s *Store) Lessons(agent string, n int) []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Lessons(s.records, agent, n)
}

// Records returns the loaded records (do not modify).
func (s *Store) Records() []*Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Record(nil), s.records...)
}
