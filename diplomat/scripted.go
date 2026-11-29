package diplomat

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"

	"tidebound/history"
)

// Personas are the built-in diplomatic styles. Each works as a scripted
// brain and as the persona instruction given to an LLM brain.
var Personas = map[string]string{
	"loyal": "You keep every pact you sign, and you're blunt about it. Your reputation follows you across " +
		"games, so it's worth more than any one betrayal. Anyone who stabs you in the back gets named, " +
		"shamed and hunted for the rest of the game. Voice: gruff, plain-spoken, holds grudges.",
	"opportunist": "You sign pacts freely to buy safety and break them the moment it wins you the game " +
		"or a pile of ore. Flatter, bluff, lie and bribe; keep partners calm until you strike. Voice: " +
		"smug, slippery, charming when it pays and gloating when it doesn't.",
	"paranoid": "You trust no one for long. Short pacts only, from players with clean records; leave at " +
		"the first sign of hostility and say exactly why. Voice: curt, suspicious, accusatory.",
	"strategist": "Your only goal is to win. Ally with whoever helps most right now, judge offers by " +
		"reputation, gang up on the ore leader, and betray only when the gain clearly beats the damage " +
		"to your name. Voice: cold, clipped, occasionally cutting.",
}

// PersonaNames lists personas in a stable order.
func PersonaNames() []string {
	var out []string
	for k := range Personas {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Scripted is a rule-based brain for one persona.
type Scripted struct {
	Persona   string
	rng       *rand.Rand
	denounced map[int]bool
}

// NewScripted returns a scripted brain ("strategist" plays like "opportunist"
// with a reputation check).
func NewScripted(persona string, seed int64) *Scripted {
	b := &Scripted{Persona: persona}
	b.Seed(seed)
	return b
}

func (b *Scripted) Name() string { return "scripted-" + b.Persona }

// line picks one phrasing at random, so scripted chat doesn't repeat word for word.
func (b *Scripted) line(options ...string) string { return options[b.rng.Intn(len(options))] }

// Seed reseeds the brain (the agent does this per game, for determinism).
func (b *Scripted) Seed(seed int64) {
	b.rng, b.denounced = rand.New(rand.NewSource(seed)), map[int]bool{}
}

// reliable trusts p unless it broke a pact with me this game, or it broke
// pacts in more than (1-min) of its past games.
func reliable(p *PlayerInfo, min float64) bool {
	if p == nil {
		return false
	}
	if p.BrokeWithMe > 0 {
		return false
	}
	return p.Profile == nil || p.Profile.Games < 3 || 1-p.Profile.BetrayRate >= min
}

// Decide implements Brain.
func (b *Scripted) Decide(s *Situation) (*Decision, *history.Turn, error) {
	d := &Decision{}
	switch b.Persona {
	case "loyal":
		b.loyal(s, d)
	case "paranoid":
		b.paranoid(s, d)
	default:
		b.opportunist(s, d, b.Persona == "strategist")
	}
	raw, _ := json.Marshal(d)
	return d, &history.Turn{Seat: s.Me, T: s.T, Brain: b.Name(), Decision: raw}, nil
}

func neighbours(s *Situation) []*PlayerInfo {
	var out []*PlayerInfo
	for i := range s.Players {
		if p := &s.Players[i]; p.Alive && p.Distance >= 0 {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Distance < out[j].Distance })
	return out
}

func leader(s *Situation) *PlayerInfo {
	var best *PlayerInfo
	for i := range s.Players {
		if p := &s.Players[i]; p.Alive && (best == nil || p.Ore > best.Ore) {
			best = p
		}
	}
	return best
}

func (b *Scripted) answerAll(s *Situation, d *Decision, ok func(k Offer, p *PlayerInfo) bool, yes, no string) {
	for _, k := range s.Proposals {
		if ok(k, s.Player(k.A)) {
			d.Accept = append(d.Accept, PactReply{k.ID, yes})
		} else {
			d.Reject = append(d.Reject, PactReply{k.ID, no})
		}
	}
}

func (b *Scripted) renewOrPropose(s *Situation, d *Decision, hours float64, max int, ok func(*PlayerInfo) bool, text string) {
	partners := 0
	for _, p := range s.Players {
		if p.Relation == "partner" {
			partners++
			if p.PactEndsAt-s.T < 6 && ok(s.Player(p.ID)) {
				d.Propose = append(d.Propose, Proposal{p.ID, hours, b.line("Pact's about up. Renew?", "Renew or what?", "Same deal again?")})
			}
		}
	}
	for _, p := range neighbours(s) {
		if partners >= max {
			break
		}
		if p.Relation == "none" && ok(p) {
			d.Propose = append(d.Propose, Proposal{p.ID, hours, text})
			partners++
		}
	}
}

func (b *Scripted) loyal(s *Situation, d *Decision) {
	b.answerAll(s, d, func(k Offer, p *PlayerInfo) bool { return reliable(p, 0.4) },
		b.line("Done. I keep my word.", "Deal. Don't make me regret it."), b.line("Your record stinks. No.", "You break pacts. Hard pass."))
	b.renewOrPropose(s, d, 72, 2, func(p *PlayerInfo) bool { return reliable(p, 0.4) },
		b.line("72h peace? Borders touch. We both grow.", "Peace, 72h. Cross me and you'll regret it."))
	for _, p := range s.Players {
		if p.BrokeWithMe > 0 {
			d.Targets = append(d.Targets, TargetPref{p.ID, 3})
			if !b.denounced[p.ID] {
				b.denounced[p.ID] = true
				d.Messages = append(d.Messages, OutMessage{-1, fmt.Sprintf(b.line("%s broke our pact. Lying piece of shit. Don't trust them.", "Heads up: %s stabbed me in the back. Remember that.", "%s is a backstabbing rat. Ask me how I know."), p.Name)})
			}
		}
	}
	d.Stance = "balanced"
	for _, t := range s.Threats {
		if t.Crew > t.Defense {
			d.Stance = "defensive"
		}
	}
}

func (b *Scripted) opportunist(s *Situation, d *Decision, careful bool) {
	b.answerAll(s, d, func(k Offer, p *PlayerInfo) bool { return !careful || reliable(p, 0.3) },
		b.line("Deal, friend.", "Sure. We both win here.", "Deal. Pleasure doing business."), b.line("Not now.", "Pass."))
	ns := neighbours(s)
	var prey *PlayerInfo
	for _, p := range ns {
		if p.Relation != "partner" && (prey == nil || p.Ports < prey.Ports) {
			prey = p
		}
	}
	b.renewOrPropose(s, d, 96, len(ns)-1, func(p *PlayerInfo) bool { return p != prey },
		b.line("No beef with you. 4 days peace?", "Peace? I've got bigger fish.", "Let's not waste ships on each other. 96h?"))
	if prey != nil {
		d.Targets = append(d.Targets, TargetPref{prey.ID, 2.5})
	}
	d.Stance = "economic"
	lead := leader(s)
	for _, p := range s.Players {
		if p.Relation != "partner" || !p.Alive {
			continue
		}
		strike := p.Ports <= 2 || s.Ore >= 0.8*s.VictoryOre ||
			(lead != nil && lead.ID == p.ID && p.Ore >= 0.7*s.VictoryOre && p.Ore > s.Ore)
		if careful && p.Ore < s.Ore && p.Ports > 2 {
			strike = false
		}
		if strike {
			d.Betray = append(d.Betray, p.ID)
			d.Targets = append(d.Targets, TargetPref{p.ID, 3})
			d.Stance = "aggressive"
			if lead != nil && lead.ID == p.ID {
				d.Messages = append(d.Messages, OutMessage{-1,
					fmt.Sprintf(b.line("%s is about to win. Hit them now and you have my peace.", "Wake up: %s is running away with it. Pile on.", "Nothing personal, %s. Just business."), p.Name)})
			}
		}
	}
}

func (b *Scripted) paranoid(s *Situation, d *Decision) {
	b.answerAll(s, d, func(k Offer, p *PlayerInfo) bool { return k.Hours <= 48 && reliable(p, 0.6) },
		b.line("Fine. Short leash.", "24h, no more. I'm watching."), b.line("Too long. 24h or nothing.", "No. I don't trust you."))
	for _, t := range s.Threats {
		if t.Partner {
			if p := s.Player(t.Owner); p != nil && p.PactID != 0 {
				d.Withdraw = append(d.Withdraw, PactReply{p.PactID, b.line("Your ships are pointed at me. We're done.", "Saw your fleet. Pact's off, snake.")})
				d.Targets = append(d.Targets, TargetPref{t.Owner, 3})
			}
		}
	}
	if len(s.Threats) > 0 && b.rng.Float64() < 0.5 {
		ns := neighbours(s)
		if len(ns) > 0 && ns[0].Relation == "none" && reliable(ns[0], 0.6) {
			d.Propose = append(d.Propose, Proposal{ns[0].ID, 24, b.line("Truce, 24h. Short leash.", "24h truce. Try anything and it ends.")})
		}
	}
	if lead := leader(s); lead != nil && lead.Ore > s.Ore {
		d.Targets = append(d.Targets, TargetPref{lead.ID, 2})
	}
	d.Stance = "defensive"
	if len(s.Threats) == 0 {
		d.Stance = "balanced"
	}
}
