// Package diplomat is the diplomacy layer: an agent that talks, makes and
// breaks pacts, and steers a tactical policy through intents. Decisions come
// from a Brain, which is either a scripted persona (fast, deterministic, no
// GPU) or an LLM behind an OpenAI-compatible endpoint (for example gpt-oss on
// llama.cpp, Ollama or vLLM). The brain never moves ships itself: the policy
// does, so a slow or failing LLM never stalls the game.
package diplomat

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"tidebound/engine"
	"tidebound/history"
)

// PlayerInfo is what the agent knows about one other player.
type PlayerInfo struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Alive       bool    `json:"alive"`
	Ore         float64 `json:"ore"`
	OreRate     int     `json:"ore_rate_per_day"`
	Ports       int     `json:"ports"`
	Distance    float64 `json:"distance"` // closest pair of ports, in travel hours
	Relation    string  `json:"relation"` // partner | proposed_by_me | proposed_to_me | none
	PactID      int     `json:"pact_id,omitempty"`
	PactEndsAt  float64 `json:"pact_ends_at,omitempty"`
	Incoming    int     `json:"incoming_crew"` // their visible crew sailing at my ports
	BrokeWithMe int     `json:"broke_pacts_with_me"`
	Profile     *Rep    `json:"rep,omitempty"`     // reputation across past games
	View        *View   `json:"my_view,omitempty"` // my current relation to them (self-made agents)
}

// View is the relation state a self-made agent keeps per player.
type View struct {
	Trust     float64 `json:"trust"`
	Fear      float64 `json:"fear"`
	Hostility float64 `json:"hostility"`
	Betray    bool    `json:"betray,omitempty"`
}

// Rep is the part of a reputation worth showing a model each turn.
type Rep struct {
	Games      int     `json:"games"`
	WinRate    float64 `json:"win"`
	BetrayRate float64 `json:"betrays"`               // share of games it broke a pact
	BreaksAtH  float64 `json:"breaks_at_h,omitempty"` // mean hour of its betrayals
}

// Offer is an open pact proposal to me.
type Offer struct {
	ID        int     `json:"id"`
	A         int     `json:"from"`
	FromName  string  `json:"from_name"`
	Hours     float64 `json:"hours"`
	ExpiresAt float64 `json:"expires_at_h"`
}

// MyPact is one of my active pacts.
type MyPact struct {
	ID     int     `json:"id"`
	With   int     `json:"with"`
	Name   string  `json:"with_name"`
	EndsAt float64 `json:"ends_at_h"`
	Notice bool    `json:"notice_given,omitempty"`
}

// Threat is a visible hostile ship heading for one of my ports.
type Threat struct {
	Ship    int     `json:"ship"`
	Owner   int     `json:"owner"`
	Crew    int     `json:"crew"`
	Port    int     `json:"port"`
	ETA     float64 `json:"eta_h"`
	Partner bool    `json:"from_partner"`
	Defense int     `json:"port_crew_plus_shield"`
}

// PortSummary is one of my ports.
type PortSummary struct {
	ID     int         `json:"id"`
	Kind   engine.Kind `json:"kind"`
	Crew   int         `json:"crew"`
	Shield int         `json:"shield"`
	Specs  []string    `json:"specialists,omitempty"`
}

// Situation is everything a brain may use. It contains only what the
// player's own observation shows plus the history store.
type Situation struct {
	T           float64          `json:"hour"`
	MaxH        float64          `json:"game_ends_at_hour"`
	VictoryOre  float64          `json:"victory_ore"`
	Me          int              `json:"me"`
	Name        string           `json:"my_name"`
	Persona     string           `json:"persona"`
	MyRep       *history.Profile `json:"-"` // my own record over recent games (for the diplomacy network)
	Ore         float64          `json:"my_ore"`
	OreRate     int              `json:"my_ore_rate_per_day"`
	TotalCrew   int              `json:"my_total_crew"`
	Cap         int              `json:"my_crew_cap"`
	Ports       []PortSummary    `json:"my_ports"`
	Players     []PlayerInfo     `json:"players"`
	Threats     []Threat         `json:"threats"`
	NewMessages []string         `json:"new_messages"` // "h52 P3 → you: …", oldest first
	TextLeft    int              `json:"texts_left_today"`
	PactRoom    int              `json:"pacts_you_can_still_join"` // -1 = no limit
	MaxPacts    int              `json:"max_pacts"`
	Proposals   []Offer          `json:"offers_to_me"`
	Pacts       []MyPact         `json:"my_pacts"` // active only
	Binding     bool             `json:"pacts_are_binding"`
	NoticeH     float64          `json:"withdraw_notice_h"`
	MaxPactH    float64          `json:"max_pact_h"`
	Stance      string           `json:"current_stance,omitempty"`
	Stances     []string         `json:"stances,omitempty"`
	SelfMade    bool             `json:"-"`
	NPlayers    int              `json:"-"` // number of players
	Notes       string           `json:"my_notes"`
	Lessons     []string         `json:"lessons_from_past_games"`
	Betraying   []int            `json:"currently_betraying"`

	obs   *engine.Observation
	cfg   *engine.Config
	inbox []engine.Message // the unread messages behind NewMessages (for scripted brains)
}

// Player returns info for id, or nil.
func (s *Situation) Player(id int) *PlayerInfo {
	for i := range s.Players {
		if s.Players[i].ID == id {
			return &s.Players[i]
		}
	}
	return nil
}

// Forecast runs the attack forecast tool on this situation.
func (s *Situation) Forecast(src, target, crew int) Forecast {
	return forecastAttack(s.obs, s.cfg, src, target, crew)
}

// Decision is a brain's answer for one diplomacy turn. Every field is optional.
type Decision struct {
	Messages []OutMessage `json:"messages,omitempty"`
	Propose  []Proposal   `json:"propose,omitempty"`
	Accept   []PactReply  `json:"accept,omitempty"`
	Reject   []PactReply  `json:"reject,omitempty"`
	Withdraw []PactReply  `json:"withdraw,omitempty"`
	// Betray lists partners whose ports the policy may attack again even
	// though a pact is active (without notice; the engine records a breach).
	Betray []int `json:"betray,omitempty"`
	// Relations updates my view of players (self-made agents); omitted
	// fields keep their value.
	Relations []RelationUpdate `json:"relations,omitempty"`
	// Targets replaces target preferences (weight >1 attack more, <1 less, 0 never).
	Targets []TargetPref `json:"targets,omitempty"`
	Stance  string       `json:"stance,omitempty"`
	Gifts   []Gift       `json:"gifts,omitempty"`
	Back    []int        `json:"back,omitempty"`
	Notes   string       `json:"notes,omitempty"` // private memory carried to the next turn
}

// OutMessage is a text message; To -1 broadcasts.
type OutMessage struct {
	To   int    `json:"to"`
	Text string `json:"text"`
}

// Proposal offers a peace pact.
type Proposal struct {
	To    int     `json:"to"`
	Hours float64 `json:"hours"`
	Text  string  `json:"text,omitempty"`
}

// PactReply answers or leaves a pact.
type PactReply struct {
	Pact int    `json:"pact"`
	Text string `json:"text,omitempty"`
}

// RelationUpdate changes my view of one player.
type RelationUpdate struct {
	Player    int      `json:"player"`
	Trust     *float64 `json:"trust,omitempty"`
	Fear      *float64 `json:"fear,omitempty"`
	Hostility *float64 `json:"hostility,omitempty"`
	Betray    *bool    `json:"betray,omitempty"`
}

// TargetPref weights a player as a target.
type TargetPref struct {
	Player int     `json:"player"`
	Weight float64 `json:"weight"`
}

// Gift sends crew to another player (as a gift ship to their nearest port).
type Gift struct {
	To   int `json:"to"`
	Crew int `json:"crew"`
}

// Brain makes diplomacy decisions.
type Brain interface {
	Name() string
	Decide(s *Situation) (*Decision, *history.Turn, error)
}

// Reflector can write a lesson after a game.
type Reflector interface {
	Reflect(summary string) (string, error)
}

// SelfAuthor rewrites a self-made agent's identity after a game.
type SelfAuthor interface {
	Rewrite(name, summary, identity string) (string, error)
}

// ProfileSource provides reputations and lessons (a *history.Store).
type ProfileSource interface {
	Profile(agent string) history.Profile
	Lessons(agent string, n int) []string
}

func buildSituation(obs *engine.Observation, cfg *engine.Config, a *Agent, newMsgs []engine.Message) *Situation {
	me := obs.Me
	s := &Situation{T: obs.T, MaxH: cfg.MaxHours, VictoryOre: cfg.VictoryOre, Me: me, Persona: a.Persona,
		TotalCrew: obs.TotalCrew, Cap: obs.Cap, NewMessages: chatLines(newMsgs, me, obs), inbox: newMsgs, TextLeft: obs.TextLeft,
		PactRoom: obs.PactRoom, MaxPacts: cfg.MaxPacts,
		Binding: cfg.BindingPacts,
		NoticeH: cfg.PactNoticeH, MaxPactH: cfg.MaxPactH, Stance: a.stance, Stances: a.stances(),
		Notes: a.notes, obs: obs, cfg: cfg}
	if s.NewMessages == nil {
		s.NewMessages = []string{}
	}
	s.NPlayers = len(obs.Players)
	if a.SelfMade {
		s.SelfMade, s.Stance, s.Stances = true, "", nil
		s.Persona = a.Identity
	}
	for b := range a.betraying {
		s.Betraying = append(s.Betraying, b)
	}
	sort.Ints(s.Betraying)
	for _, pl := range obs.Players {
		if pl.ID == me {
			s.Name, s.Ore, s.OreRate = pl.Name, pl.Ore, pl.OreRate
		}
	}
	mine := obs.Mine()
	for _, p := range mine {
		ps := PortSummary{ID: p.ID, Kind: p.Kind, Crew: p.Crew, Shield: int(p.Shield)}
		for _, sp := range p.Specs {
			if sp.Owner == me && !sp.Captive {
				ps.Specs = append(ps.Specs, sp.Kind)
			}
		}
		s.Ports = append(s.Ports, ps)
	}
	minePort := map[int]engine.PortView{}
	for _, p := range mine {
		minePort[p.ID] = p
	}
	partner := map[int]*engine.Pact{}
	for i := range obs.Pacts {
		k := &obs.Pacts[i]
		if k.Status == engine.PactActive {
			partner[k.Other(me)] = k
			s.Pacts = append(s.Pacts, MyPact{ID: k.ID, With: k.Other(me), Name: nameOf(obs, k.Other(me)), EndsAt: round1(k.EndsAt), Notice: k.Withdrawn != engine.None})
		}
		if k.Status == engine.PactProposed && k.B == me && obs.T <= k.ProposedAt+cfg.ProposalTTLH {
			s.Proposals = append(s.Proposals, Offer{ID: k.ID, A: k.A, FromName: nameOf(obs, k.A), Hours: k.Hours, ExpiresAt: round1(k.ProposedAt + cfg.ProposalTTLH)})
		}
	}
	if s.Pacts == nil {
		s.Pacts = []MyPact{}
	}
	if s.Proposals == nil {
		s.Proposals = []Offer{}
	}
	for _, sh := range obs.Ships {
		if sh.Owner == me || sh.Gift {
			continue
		}
		if p, ok := minePort[sh.TargetPort]; ok {
			s.Threats = append(s.Threats, Threat{Ship: sh.ID, Owner: sh.Owner, Crew: sh.Crew, Port: p.ID,
				ETA: math.Round(sh.ETA*10) / 10, Partner: partner[sh.Owner] != nil, Defense: p.Crew + int(p.Shield)})
		}
	}
	if s.Threats == nil {
		s.Threats = []Threat{}
	}
	for _, pl := range obs.Players {
		if pl.ID == me {
			continue
		}
		info := PlayerInfo{ID: pl.ID, Name: pl.Name, Alive: pl.Alive, Ore: pl.Ore, OreRate: pl.OreRate,
			Ports: pl.Ports, Relation: "none", Distance: math.Inf(1)}
		for _, theirs := range obs.Ports {
			if theirs.Owner != pl.ID {
				continue
			}
			for _, m := range mine {
				info.Distance = math.Min(info.Distance, obs.TravelH(m.ID, theirs.ID))
			}
		}
		if math.IsInf(info.Distance, 1) {
			info.Distance = -1
		}
		info.Distance = math.Round(info.Distance*10) / 10
		if k := partner[pl.ID]; k != nil {
			info.Relation, info.PactID, info.PactEndsAt = "partner", k.ID, k.EndsAt
		}
		for _, k := range obs.Pacts {
			if k.Status == engine.PactProposed && k.Party(pl.ID) && info.Relation == "none" {
				if k.A == me {
					info.Relation = "proposed_by_me"
				} else {
					info.Relation = "proposed_to_me"
				}
				info.PactID = k.ID
			}
			if k.Status == engine.PactBroken && k.BrokenBy == pl.ID {
				info.BrokeWithMe++
			}
		}
		for _, t := range s.Threats {
			if t.Owner == pl.ID {
				info.Incoming += t.Crew
			}
		}
		if r := a.rel[pl.ID]; r != nil && a.SelfMade {
			info.View = &View{Trust: round2(r.Trust), Fear: round2(r.Fear), Hostility: round2(r.Hostility),
				Betray: a.betraying[pl.ID]}
		}
		if a.Memory != nil {
			p := a.Memory.Profile(pl.Name)
			info.Profile = &Rep{Games: p.Games, WinRate: p.WinRate, BetrayRate: p.BetrayRate, BreaksAtH: p.MeanBreachH}
		}
		s.Players = append(s.Players, info)
	}
	if a.Memory != nil {
		s.Lessons = a.Memory.Lessons(a.ID, 5)
		me := a.Memory.Profile(a.ID)
		s.MyRep = &me
	}
	if s.Lessons == nil {
		s.Lessons = []string{}
	}
	return s
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// nameOf is a player's name, or "P<id>" when unknown.
func nameOf(obs *engine.Observation, p int) string {
	for _, pl := range obs.Players {
		if pl.ID == p && pl.Name != "" {
			return pl.Name
		}
	}
	return fmt.Sprintf("P%d", p)
}

// chatLines renders messages compactly by name, e.g.
// "h52 agent-4 → you: [propose #7] deal?".
func chatLines(ms []engine.Message, me int, obs *engine.Observation) []string {
	var out []string
	for _, m := range ms {
		to := "all"
		if m.To == me {
			to = "you"
		} else if m.To >= 0 {
			to = nameOf(obs, m.To)
		}
		line := fmt.Sprintf("h%.0f %s → %s: ", m.T, nameOf(obs, m.From), to)
		if m.Kind != engine.MsgText {
			line += fmt.Sprintf("[%s #%d] ", m.Kind, m.Pact)
		}
		out = append(out, strings.TrimSpace(line+m.Text))
	}
	return out
}
