package diplomat

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"tidebound/engine"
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
	Persona    string
	rng        *rand.Rand
	denounced  map[int]bool
	lastNeedle float64
	lastLine   string
	repliedAt  map[int]float64 // last time I answered each player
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
	b.lastNeedle, b.lastLine, b.repliedAt = -1e9, "", map[int]float64{}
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
	b.chat(s, d)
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
				d.Propose = append(d.Propose, Proposal{p.ID, hours, b.line("Our pact is about to run out. It's worked for both of us; same terms again?", "Clock's almost up on our deal. I'd renew; you've been decent to share a border with.", "Pact ends soon. Renew it, or tell me now if you're planning something.")})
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
		b.line("Done. I keep my word, and I expect the same from you.", "Deal. Cross me and every player here hears about it.", "Agreed. Stay off my ports and we'll both do fine."), b.line("Your record says you break pacts. Not a chance.", "No. I've seen how you treat partners, and I'm not next.", "Hard pass. Come back when people can trust your word."))
	b.renewOrPropose(s, d, 72, 2, func(p *PlayerInfo) bool { return reliable(p, 0.4) },
		b.line("Our borders touch. Three days of peace and we both grow instead of bleeding ships. Deal?", "72 hours of peace. I don't break pacts, but cross me and you'll regret it.", "No point in us fighting while others get rich. Peace for 72h?"))
	for _, p := range s.Players {
		if p.BrokeWithMe > 0 {
			d.Targets = append(d.Targets, TargetPref{p.ID, 3})
			if !b.denounced[p.ID] {
				b.denounced[p.ID] = true
				d.Messages = append(d.Messages, OutMessage{-1, fmt.Sprintf(b.line("Everyone listen: %s broke our pact and hit my ports. Lying piece of shit. Don't sign anything with them.", "Heads up, all of you: %s stabbed me in the back mid-pact. Remember that when they come asking for peace.", "%s is a backstabbing rat. I kept my word and they hit me anyway. Ask me how I know."), p.Name)})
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
		b.line("Deal, friend. Smartest move anyone's made all game.", "Sure. We both get richer this way; fighting is for suckers.", "Deal. Pleasure doing business with someone sensible."), b.line("Not now. Maybe later, if you make it worth my while.", "Pass. You're not offering me anything I need yet."))
	ns := neighbours(s)
	var prey *PlayerInfo
	for _, p := range ns {
		if p.Relation != "partner" && (prey == nil || p.Ports < prey.Ports) {
			prey = p
		}
	}
	b.renewOrPropose(s, d, 96, len(ns)-1, func(p *PlayerInfo) bool { return p != prey },
		b.line("I've got no beef with you. Four days of peace and we both focus on easier targets?", "Peace? I've got bigger fish to fry, and so do you. 96 hours, let's say.", "Why waste ships on each other when there's ore lying around? Peace for four days."))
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
					fmt.Sprintf(b.line("%s is about to win this thing. Hit them now and you have my peace, whoever you are.", "Wake up, people: %s is running away with it. Pile on or we all lose.", "Nothing personal, %s. You got too rich, and that makes you everyone's problem."), p.Name)})
			}
		}
	}
}

func (b *Scripted) paranoid(s *Situation, d *Decision) {
	b.answerAll(s, d, func(k Offer, p *PlayerInfo) bool { return k.Hours <= 48 && reliable(p, 0.6) },
		b.line("Fine. Short leash, though. One ship pointed my way and it's over.", "24 hours, no more. I'm watching every launch you make."), b.line("Too long. Offer me 24 hours or nothing.", "No. I don't trust you, and nothing you've done says I should."))
	for _, t := range s.Threats {
		if t.Partner {
			if p := s.Player(t.Owner); p != nil && p.PactID != 0 {
				d.Withdraw = append(d.Withdraw, PactReply{p.PactID, b.line("Your ships are pointed at my ports. Don't insult me with excuses; we're done.", "Saw your fleet heading my way. Pact's off, snake, and everyone will know why.")})
				d.Targets = append(d.Targets, TargetPref{t.Owner, 3})
			}
		}
	}
	if len(s.Threats) > 0 && b.rng.Float64() < 0.5 {
		ns := neighbours(s)
		if len(ns) > 0 && ns[0].Relation == "none" && reliable(ns[0], 0.6) {
			d.Propose = append(d.Propose, Proposal{ns[0].ID, 24, b.line("Truce for 24 hours. Short leash, and I'm counting your ships.", "24h truce. Try anything and it ends, loudly.")})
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

// Chat lines by persona and the sender's relation to me (partner, enemy or
// other). %s is the other player's name.
var replies = map[string]map[string][]string{
	"loyal": {
		"partner": {"%s, I hear you. My word stands: nobody touches your border while our pact holds.",
			"Good to hear from you, %s. Keep your ships off my ports and I'll do the same; that's how this works.",
			"Noted, %s. You've been straight with me so far. Don't let that change."},
		"enemy": {"Save it, %s. You broke your word once; you don't get a second chance with me.",
			"Talk all you want, %s. I remember what you did, and so will everyone else.",
			"Nothing you say matters now, %s. You're a backstabbing piece of shit and I'm coming for your rigs."},
		"other": {"Straight answer, %s: I sign pacts and I keep them. Offer me peace and mean it.",
			"I don't play games, %s. If you want peace, propose it and stick to it.",
			"Fair enough, %s. Show me a clean record and we can talk."},
	},
	"opportunist": {
		"partner": {"Always a pleasure, %s! Between the two of us we can carve this map up nicely.",
			"Couldn't agree more, %s. Trust me, I've got your back... for now, ha.",
			"%s, my friend, you're the only one here with any sense. Let's keep it that way."},
		"enemy": {"Oh come on, %s, no hard feelings. It was business. Want to make some money together?",
			"Easy, %s. That's yesterday's news. The real threat is whoever's leading on ore, not me.",
			"Cry about it, %s. You'd have done the same thing in my seat."},
		"other": {"%s! Glad you reached out. I'm always open to a deal that makes us both rich.",
			"Interesting, %s. Let's talk numbers: what's in it for me?",
			"Sure, %s, I'm listening. Peace now, and we can sort out the details later."},
	},
	"paranoid": {
		"partner": {"I read you, %s. Just know I'm watching every ship you launch.",
			"Fine, %s. As long as your fleet stays home, we're good. The moment it doesn't, we're done.",
			"Hm. Why are you telling me this, %s? What do you actually want?"},
		"enemy": {"Not interested, %s. I've seen what you do to people who trust you.",
			"Get lost, %s. Every word out of you is a setup.",
			"Back off, %s. Point a single ship at me and I'll burn your ports down."},
		"other": {"Why should I believe you, %s? Everyone here lies.",
			"Maybe, %s. Short pacts only, and I walk at the first sign of trouble.",
			"I'll think about it, %s. Don't take silence as a yes."},
	},
	"strategist": {
		"partner": {"Acknowledged, %s. The numbers favour us both staying aligned for now.",
			"Agreed, %s. Point your fleet at the ore leader; that's where this game is decided.",
			"Understood, %s. Keep it efficient and we both finish near the top."},
		"enemy": {"You made your choice, %s. It cost you more than it cost me.",
			"Spare me, %s. Your reliability is a number now, and it isn't a good one.",
			"I don't hold grudges, %s. I keep records. Yours is ugly."},
		"other": {"Make me a concrete offer, %s: hours, terms, and what you bring.",
			"Possibly, %s. What's your plan against the ore leader?",
			"I'll consider it, %s. Your track record will decide."},
	},
}

// needles are unprompted lines aimed at the ore leader.
var needles = map[string][]string{
	"loyal": {"%s is getting fat on ore. Anyone with a spine should help cut them down to size.",
		"I'll say it plainly: if nobody slows %s down, we're all playing for second.",
		"%s, you're doing well. Enjoy it while it lasts.",
		"Anyone else tired of watching %s count their ore? I am."},
	"opportunist": {"Hey %s, lovely rigs you've got there. Shame if something happened to them.",
		"Everyone notice how quiet %s has gone? That's what winning looks like. Just saying.",
		"%s, buddy, you're making the rest of us look bad. Share some of that ore, why don't you?",
		"Psst. Whoever helps me take a bite out of %s gets a very friendly neighbour. Just putting it out there."},
	"paranoid": {"I see you, %s. Every ship you build, I count.",
		"%s is too quiet and too rich. That never ends well for the rest of us.",
		"Nobody gets that much ore without stabbing someone. Right, %s?"},
	"strategist": {"%s leads on ore. Anyone who'd like to finish better than second should be hitting them now.",
		"At this rate %s wins in a few days. Do the arithmetic and act accordingly.",
		"%s, impressive economy. Unfortunately for you, the rest of us can count too."},
}

// comebacks answer a broadcast that names me (usually a needle).
var comebacks = map[string][]string{
	"loyal": {"Funny, %s. Come say that with ships instead of words.",
		"I earned every ore I have, %s, without stabbing anyone. Can you say the same?"},
	"opportunist": {"Jealous, %s? Don't worry, there's room at the top. Well, not really.",
		"Big talk from you, %s. Want to make a deal instead of crying in public?"},
	"paranoid": {"There it is. %s wants a pile-on. Everyone, ask yourselves who benefits.",
		"Keep my name out of your mouth, %s. I know exactly what you're planning."},
	"strategist": {"Noted, %s. Rallying others against me is the obvious play. It's also too late.",
		"Predictable, %s. Your own numbers say you can't catch me alone."},
}

// rebuffs answer a rejected offer or a withdrawal aimed at me.
var rebuffs = map[string][]string{
	"loyal":       {"Your loss, %s. I'd have kept my end.", "Fine, %s. Remember you walked away, not me."},
	"opportunist": {"Suit yourself, %s. The offer won't come back this cheap.", "Ouch, %s. I'll survive. Will you?"},
	"paranoid":    {"Knew it. Thanks for showing your hand, %s.", "Of course, %s. I never trusted you anyway."},
	"strategist":  {"Understood, %s. I'll plan accordingly.", "Your choice, %s. I'll make sure it costs you."},
}

// chat answers players who talk to me (direct texts, broadcasts that name
// me, rejected offers and walk-outs) and now and then needles the ore
// leader, within today's text budget.
func (b *Scripted) chat(s *Situation, d *Decision) {
	left := s.TextLeft - len(d.Messages)
	pick := func(table map[string][]string, name string) string {
		lines := table[b.Persona]
		if lines == nil {
			lines = table["strategist"]
		}
		line := b.line(lines...)
		if line == b.lastLine && len(lines) > 1 { // don't repeat the last line
			line = b.line(lines...)
		}
		b.lastLine = line
		return fmt.Sprintf(line, name)
	}
	pool := replies[b.Persona]
	if pool == nil {
		pool = replies["strategist"]
	}
	me := s.Name
	answered := map[int]bool{}
	for _, m := range s.inbox {
		if left <= 0 || len(answered) >= 2 {
			break
		}
		p := s.Player(m.From)
		if p == nil || !p.Alive || answered[m.From] {
			continue
		}
		if t, ok := b.repliedAt[m.From]; ok && s.T-t < 24 { // one answer per player per day: no reply loops
			continue
		}
		var text string
		switch {
		case m.Kind == engine.MsgText && m.To == s.Me && b.rng.Float64() < 0.85:
			rel := "other"
			if p.BrokeWithMe > 0 {
				rel = "enemy"
			} else if p.Relation == "partner" {
				rel = "partner"
			}
			line := b.line(pool[rel]...)
			text = fmt.Sprintf(line, p.Name)
		case m.Kind == engine.MsgText && m.To < 0 && me != "" && strings.Contains(m.Text, me) && b.rng.Float64() < 0.6:
			text = pick(comebacks, p.Name)
		case (m.Kind == engine.MsgReject || m.Kind == engine.MsgWithdraw) && m.To == s.Me && b.rng.Float64() < 0.5:
			text = pick(rebuffs, p.Name)
		}
		if text != "" {
			d.Messages = append(d.Messages, OutMessage{m.From, text})
			answered[m.From] = true
			b.repliedAt[m.From] = s.T
			left--
		}
	}
	if len(answered) == 0 && left > 2 && s.T-b.lastNeedle >= 24 && b.rng.Float64() < 0.35 {
		if lead := leader(s); lead != nil && lead.Ore > s.Ore && lead.Ore > 40 {
			d.Messages = append(d.Messages, OutMessage{-1, pick(needles, lead.Name)})
			b.lastNeedle = s.T
		}
	}
}
