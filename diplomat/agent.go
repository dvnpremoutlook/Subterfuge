package diplomat

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	"tidebound/engine"
	"tidebound/history"
	"tidebound/policy"
)

// Agent is a seat that pairs a Brain (diplomacy) with a policy (tactics).
type Agent struct {
	ID       string // identity for reputations, e.g. "llm-opportunist"
	Persona  string
	Brain    Brain
	Fallback Brain // used when Brain errors (nil = skip the turn)
	Tactics  policy.IntentAware
	Archive  *policy.Archive // stance -> genome; nil = DefaultGenome for every stance
	Memory   ProfileSource   // nil = no reputations or lessons

	TalkEveryH float64 // routine diplomacy cadence (urgent turns happen sooner)
	MinGapH    float64 // never two brain turns closer than this
	MaxTexts   int     // text messages sent per turn at most (the engine also has a daily budget)
	MaxUnread  int     // unread messages kept for the next turn (oldest dropped)
	CooldownH  float64 // do not re-propose to the same player sooner than this
	Variety    float64 // chance to start on a random archive elite instead of the stance's best
	// SelfMade agents have no assigned persona: they keep a self-description
	// (Identity) that they rewrite after every game, and steer the tactics
	// through relations (trust, fear, hostility, betray) instead of targets.
	SelfMade bool
	Identity string

	Turns         []history.Turn
	Errors        int // brain turns that failed
	FallbackTurns int // turns decided by the fallback brain

	me        int
	cfg       *engine.Config
	rng       *rand.Rand
	seenMsg   int
	unread    []engine.Message
	lastTalk  float64
	stance    string
	notes     string
	targets   map[int]float64
	betraying map[int]bool
	proposed  map[int]float64
	accepted  map[int]bool // partners from pacts accepted this check-in
	rel       map[int]*policy.Relation
}

// IdentitySource provides self-written identities (the Postgres memory).
type IdentitySource interface {
	Identity(agent string) string
}

// NewAgent wires an agent. tactics may be nil (a policy with the archive's
// "balanced" genome is created).
func NewAgent(id, persona string, brain Brain, tactics policy.IntentAware, arch *policy.Archive, mem ProfileSource) *Agent {
	return &Agent{ID: id, Persona: persona, Brain: brain, Tactics: tactics, Archive: arch, Memory: mem,
		TalkEveryH: 6, MinGapH: 2, CooldownH: 24, MaxTexts: 3, MaxUnread: 12}
}

func (a *Agent) stances() []string { return policy.Stances }

func (a *Agent) Setup(p int, rng *rand.Rand, cfg *engine.Config) {
	a.me, a.cfg, a.rng = p, cfg, rng
	a.targets, a.betraying, a.proposed = map[int]float64{}, map[int]bool{}, map[int]float64{}
	a.rel = nil
	if is, ok := a.Memory.(IdentitySource); ok && a.SelfMade {
		a.Identity = is.Identity(a.ID)
	}
	a.lastTalk = math.Inf(-1)
	if a.stance == "" {
		a.stance = "balanced"
	}
	for _, b := range []Brain{a.Brain, a.Fallback} {
		if s, ok := b.(interface{ Seed(int64) }); ok {
			s.Seed(rng.Int63())
		}
	}
	if a.Tactics == nil {
		g := a.Archive.Pick(a.stance, rng)
		if a.Archive != nil && len(a.Archive.Elites) > 0 && rng.Float64() < a.Variety {
			g = a.Archive.Sample(rng).Genome.Clone()
		}
		a.Tactics = policy.New(g)
	}
	a.Tactics.Setup(p, rand.New(rand.NewSource(rng.Int63())), cfg)
}

func (a *Agent) FirstCheckin() float64             { return a.Tactics.FirstCheckin() }
func (a *Agent) NextCheckin(t float64) float64     { return a.Tactics.NextCheckin(t) }
func (a *Agent) ChooseHire(offers []string) string { return a.Tactics.ChooseHire(offers) }

// Act runs a diplomacy turn when one is due, then the tactical policy.
func (a *Agent) Act(obs *engine.Observation, o *engine.Orders) {
	direct := false
	for _, m := range obs.Messages {
		if m.ID > a.seenMsg {
			if m.From != a.me {
				a.unread = append(a.unread, m)
				direct = direct || m.To == a.me
			}
			a.seenMsg = m.ID
		}
	}
	if n := len(a.unread) - a.MaxUnread; n > 0 && a.MaxUnread > 0 {
		a.unread = a.unread[n:]
	}
	a.accepted = map[int]bool{}
	if a.rel == nil {
		a.initRelations(obs)
	}
	if a.Brain != nil && a.due(obs, direct) {
		s := buildSituation(obs, a.cfg, a, a.unread)
		a.unread = nil
		d, turn, err := a.Brain.Decide(s)
		if err != nil {
			a.Errors++
			if turn != nil {
				a.Turns = append(a.Turns, *turn)
			}
			if a.Fallback != nil {
				d, turn, err = a.Fallback.Decide(s)
				if turn != nil {
					turn.Fallback = true
				}
				a.FallbackTurns++
			}
		}
		if turn != nil {
			a.Turns = append(a.Turns, *turn)
		}
		if err == nil && d != nil {
			a.apply(obs, o, d)
		}
		a.lastTalk = obs.T
	}
	a.Tactics.SetIntents(a.intents(obs))
	a.Tactics.Act(obs, o)
}

// due decides whether to spend a brain turn now: on the routine cadence, or
// early for a message addressed to me, an offer to me, or a partner's ship
// heading my way. Broadcasts wait for the routine turn.
func (a *Agent) due(obs *engine.Observation, direct bool) bool {
	if obs.T-a.lastTalk < a.MinGapH {
		return false
	}
	if direct || obs.T-a.lastTalk >= a.TalkEveryH {
		return true
	}
	for _, k := range obs.Pacts { // an open proposal to me, or a partner sailing at me
		if k.Status == engine.PactProposed && k.B == a.me {
			return true
		}
	}
	partner := map[int]bool{}
	for _, k := range obs.Pacts {
		if k.Status == engine.PactActive {
			partner[k.Other(a.me)] = true
		}
	}
	mine := map[int]bool{}
	for _, p := range obs.Mine() {
		mine[p.ID] = true
	}
	for _, s := range obs.Ships {
		if partner[s.Owner] && !s.Gift && mine[s.TargetPort] {
			return true
		}
	}
	return false
}

// intents turns diplomatic state into what the policy needs: active
// partners are allies unless being betrayed.
func (a *Agent) intents(obs *engine.Observation) policy.Intents {
	in := policy.Intents{Allies: map[int]bool{}, Targets: map[int]float64{}, Stance: a.stance}
	for _, k := range obs.Pacts {
		if k.Status == engine.PactActive {
			p := k.Other(a.me)
			if !a.betraying[p] {
				in.Allies[p] = true
			}
		}
	}
	for b := range a.betraying {
		if a.ActivePactWith(obs, b) == nil {
			delete(a.betraying, b) // the pact is over (broken or ended)
		}
	}
	for p := range a.accepted {
		in.Allies[p] = true
	}
	for p, w := range a.targets {
		in.Targets[p] = w
	}
	in.Relations = map[int]policy.Relation{}
	for p, r := range a.rel {
		v := *r
		v.Partner = a.ActivePactWith(obs, p) != nil || a.accepted[p]
		v.Betray = a.betraying[p]
		in.Relations[p] = v
	}
	return in
}

// initRelations starts each relation from reputation: trust is how often a
// player has kept its word, fear how often it has betrayed.
func (a *Agent) initRelations(obs *engine.Observation) {
	a.rel = map[int]*policy.Relation{}
	for _, pl := range obs.Players {
		if pl.ID == a.me {
			continue
		}
		br := 0.5
		if a.Memory != nil {
			br = a.Memory.Profile(pl.Name).BetrayRate
		}
		a.rel[pl.ID] = &policy.Relation{Trust: 1 - br, Fear: br}
	}
}

// Relation returns my current view of player p (nil before the first check-in).
func (a *Agent) Relation(p int) *policy.Relation { return a.rel[p] }

// ActivePactWith finds my active pact with p in the observation.
func (a *Agent) ActivePactWith(obs *engine.Observation, p int) *engine.Pact {
	for i, k := range obs.Pacts {
		if k.Status == engine.PactActive && k.Party(p) && k.Party(a.me) {
			return &obs.Pacts[i]
		}
	}
	return nil
}

func (a *Agent) apply(obs *engine.Observation, o *engine.Orders, d *Decision) {
	for i, m := range d.Messages {
		if a.MaxTexts > 0 && i >= a.MaxTexts {
			break
		}
		o.Say(m.To, m.Text)
	}
	for _, r := range d.Accept {
		if o.Accept(r.Pact, r.Text) {
			for _, k := range obs.Pacts {
				if k.ID == r.Pact {
					a.accepted[k.A] = true // the observation predates the pact
				}
			}
		}
	}
	for _, r := range d.Reject {
		o.Reject(r.Pact, r.Text)
	}
	for _, r := range d.Withdraw {
		o.Withdraw(r.Pact, r.Text)
	}
	for _, p := range d.Propose {
		if last, ok := a.proposed[p.To]; ok && obs.T-last < a.CooldownH {
			continue
		}
		if o.Propose(p.To, math.Min(p.Hours, a.cfg.MaxPactH), p.Text) != 0 {
			a.proposed[p.To] = obs.T
		}
	}
	for _, b := range d.Betray {
		if a.ActivePactWith(obs, b) != nil {
			a.betraying[b] = true
		}
	}
	if d.Targets != nil {
		a.targets = map[int]float64{}
		for _, t := range d.Targets {
			w := math.Max(0, math.Min(5, t.Weight))
			a.targets[t.Player] = w
			if r := a.rel[t.Player]; r != nil { // scripted brains steer by targets
				r.Hostility = clamp01((w - 1) / 2)
			}
		}
	}
	for _, u := range d.Relations {
		r := a.rel[u.Player]
		if r == nil {
			continue
		}
		if u.Trust != nil {
			r.Trust = clamp01(*u.Trust)
		}
		if u.Fear != nil {
			r.Fear = clamp01(*u.Fear)
		}
		if u.Hostility != nil {
			r.Hostility = clamp01(*u.Hostility)
		}
		if u.Betray != nil {
			if *u.Betray && a.ActivePactWith(obs, u.Player) != nil {
				a.betraying[u.Player] = true
			} else if !*u.Betray {
				delete(a.betraying, u.Player)
			}
		}
	}
	if d.Stance != "" && d.Stance != a.stance {
		a.stance = d.Stance
		a.Tactics.SetGenome(a.Archive.Pick(d.Stance, a.rng))
	}
	for _, g := range d.Gifts {
		a.gift(obs, o, g)
	}
	for _, p := range d.Back {
		o.Back(p)
	}
	if d.Notes != "" {
		a.notes = d.Notes
		if r := []rune(a.notes); len(r) > 1000 {
			a.notes = string(r[:1000])
		}
	}
}

// gift sends crew from my best-stocked port to the recipient's nearest port.
func (a *Agent) gift(obs *engine.Observation, o *engine.Orders, g Gift) {
	if g.Crew <= 0 || g.To == a.me {
		return
	}
	var src *engine.PortView
	for _, p := range obs.Mine() {
		if src == nil || p.Crew > src.Crew {
			q := p
			src = &q
		}
	}
	if src == nil {
		return
	}
	dst, best := -1, math.Inf(1)
	for _, p := range obs.Ports {
		if p.Owner == g.To {
			if d := obs.Dist(src.ID, p.ID); d < best {
				dst, best = p.ID, d
			}
		}
	}
	if dst >= 0 {
		o.Launch(src.ID, dst, min(g.Crew, src.Crew), nil, true)
	}
}

// Summary describes the finished game from this agent's point of view.
func (a *Agent) Summary(g *engine.Game) string {
	var b strings.Builder
	r := g.Result
	name := func(p int) string {
		if p < 0 {
			return "nobody"
		}
		if a.SelfMade {
			return g.Players[p].Name
		}
		return fmt.Sprintf("P%d %q", p, g.Players[p].Name)
	}
	outcome := "lost"
	if r.Winner == a.me {
		outcome = "WON"
	}
	as := a.Persona
	if a.SelfMade {
		as = "yourself"
	}
	fmt.Fprintf(&b, "You were %s as %s and %s at hour %.0f (%s). Winner: %s.\n", name(a.me), as,
		outcome, r.Hours, r.Reason, name(r.Winner))
	order := make([]int, len(g.Players))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return r.Ore[order[i]] > r.Ore[order[j]] })
	for _, p := range order {
		fmt.Fprintf(&b, "  %s: %.0f ore, %d ports, alive=%v\n", name(p), r.Ore[p], r.Ports[p], r.Alive[p])
	}
	for _, k := range g.Pacts {
		if !k.Party(a.me) || k.Status == engine.PactProposed {
			continue
		}
		line := fmt.Sprintf("  pact %d with %s for %.0fh: %s", k.ID, name(k.Other(a.me)), k.Hours, k.Status)
		if k.Status == engine.PactBroken {
			line += " by " + name(k.BrokenBy)
		}
		b.WriteString(line + "\n")
	}
	if a.SelfMade && a.Memory != nil {
		pr := a.Memory.Profile(a.ID)
		fmt.Fprintf(&b, "Your record before this game: %d games, %d wins; you broke pacts in %d of them.\n",
			pr.Games, pr.Wins, pr.BreakGames)
		var sent []string
		for _, m := range g.Messages {
			if m.From == a.me && m.Kind == engine.MsgText {
				sent = append(sent, m.Text)
			}
		}
		if n := len(sent); n > 0 {
			b.WriteString("Some things you said:\n")
			for _, i := range []int{0, n / 2, n - 1} {
				fmt.Fprintf(&b, "  %q\n", sent[i])
				if n < 3 {
					break
				}
			}
		}
	}
	if a.SelfMade && a.rel != nil {
		b.WriteString("Your view of each player at the end:\n")
		for p := range g.Players {
			if r := a.rel[p]; r != nil {
				fmt.Fprintf(&b, "  %s: trust %.1f, fear %.1f, hostility %.1f\n", name(p), r.Trust, r.Fear, r.Hostility)
			}
		}
	}
	return b.String()
}

// Lesson is a factual, LLM-free lesson stored after every game.
func (a *Agent) Lesson(g *engine.Game) string {
	r := g.Result
	var parts []string
	count := map[string]int{}
	var order []string
	note := func(s string) {
		if count[s] == 0 {
			order = append(order, s)
		}
		count[s]++
	}
	if r.Winner == a.me {
		parts = append(parts, "won")
	} else if r.Winner >= 0 {
		parts = append(parts, fmt.Sprintf("lost to %s", g.Players[r.Winner].Name))
	}
	for _, k := range g.Pacts {
		if k.Status == engine.PactBroken && k.Party(a.me) {
			if k.BrokenBy == a.me {
				note(fmt.Sprintf("I broke a pact with %s", g.Players[k.Other(a.me)].Name))
			} else {
				note(fmt.Sprintf("%s betrayed me", g.Players[k.BrokenBy].Name))
			}
		}
	}
	for _, s := range order {
		if count[s] > 1 {
			s = fmt.Sprintf("%s (x%d)", s, count[s])
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }
