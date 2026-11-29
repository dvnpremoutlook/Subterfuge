package engine

import "math"

// Message kinds.
const (
	MsgText     = "text"
	MsgPropose  = "propose"
	MsgAccept   = "accept"
	MsgReject   = "reject"
	MsgWithdraw = "withdraw"
)

// Pact statuses.
const (
	PactProposed  = "proposed"
	PactActive    = "active"
	PactRejected  = "rejected"
	PactExpired   = "expired"
	PactCancelled = "cancelled" // a party was eliminated before an answer
	PactEnded     = "ended"
	PactBroken    = "broken"
)

// Message is one diplomatic message. To == None is a broadcast. R-MSG-1
type Message struct {
	ID   int     `json:"id"`
	T    float64 `json:"t"`
	From int     `json:"from"`
	To   int     `json:"to"`
	Kind string  `json:"kind"`
	Pact int     `json:"pact,omitempty"`
	Text string  `json:"text,omitempty"`
}

// Pact is a peace agreement. A is the proposer. R-PACT-1
type Pact struct {
	ID         int     `json:"id"`
	A          int     `json:"a"`
	B          int     `json:"b"`
	Hours      float64 `json:"hours"`
	ProposedAt float64 `json:"proposed_at"`
	StartedAt  float64 `json:"started_at"`
	EndsAt     float64 `json:"ends_at"` // set when active; moves earlier on withdrawal
	Status     string  `json:"status"`
	BrokenBy   int     `json:"broken_by"`
	Withdrawn  int     `json:"withdrawn_by"` // None unless a party gave notice
}

// Party reports whether p is one of the pact's two players.
func (k *Pact) Party(p int) bool { return k.A == p || k.B == p }

// Other returns the partner of p.
func (k *Pact) Other(p int) int {
	if k.A == p {
		return k.B
	}
	return k.A
}

func (g *Game) validPlayer(p int) bool { return p >= 0 && p < len(g.Players) }

func (g *Game) aliveP(p int) bool { return g.validPlayer(p) && g.Players[p].Alive }

func (g *Game) addMessage(from, to int, kind string, pact int, text string) *Message {
	if n := g.Cfg.MaxMessageChars; n >= 0 {
		if r := []rune(text); len(r) > n {
			text = string(r[:n])
		}
	}
	m := &Message{ID: len(g.Messages) + 1, T: g.T, From: from, To: to, Kind: kind, Pact: pact, Text: text}
	g.Messages = append(g.Messages, m)
	g.log("message", "id", m.ID, "from", from, "to", to, "kind", kind, "pact", pact, "text", text)
	return m
}

// OrderSay sends a text message; to == None broadcasts. Returns the message id or 0. R-MSG-1, R-MSG-2, R-MSG-3
func (g *Game) OrderSay(p, to int, text string) int {
	if !g.aliveP(p) || to == p || (to != None && !g.aliveP(to)) {
		return 0
	}
	if g.TextBudgetLeft(p) <= 0 {
		return 0
	}
	return g.addMessage(p, to, MsgText, 0, text).ID
}

// TextBudgetLeft is how many more text messages p may send now. R-MSG-3
func (g *Game) TextBudgetLeft(p int) int {
	used := 0
	for i := len(g.Messages) - 1; i >= 0; i-- {
		m := g.Messages[i]
		if m.T <= g.T-g.Cfg.MessageWindowH+1e-9 {
			break
		}
		if m.From == p && m.Kind == MsgText {
			used++
		}
	}
	return g.Cfg.MessageBudget - used
}

// PactByID returns a pact or nil.
func (g *Game) PactByID(id int) *Pact {
	if id < 1 || id > len(g.Pacts) {
		return nil
	}
	return g.Pacts[id-1]
}

// OrderPropose proposes a peace pact. Returns the pact id or 0. R-PACT-1
func (g *Game) OrderPropose(p, to int, hours float64, text string) int {
	if !g.aliveP(p) || to == p || !g.aliveP(to) || !(hours > 0) || hours > g.Cfg.MaxPactH {
		return 0
	}
	for _, k := range g.Pacts { // one open proposal per pair and direction
		if k.Status == PactProposed && k.A == p && k.B == to && g.T <= k.ProposedAt+g.Cfg.ProposalTTLH+1e-9 {
			return 0
		}
	}
	k := &Pact{ID: len(g.Pacts) + 1, A: p, B: to, Hours: hours, ProposedAt: g.T, Status: PactProposed,
		BrokenBy: None, Withdrawn: None}
	g.Pacts = append(g.Pacts, k)
	g.addMessage(p, to, MsgPropose, k.ID, text)
	return k.ID
}

func (g *Game) answerable(p, id int) *Pact {
	k := g.PactByID(id)
	if k == nil || k.Status != PactProposed || k.B != p || !g.aliveP(p) {
		return nil
	}
	if g.T > k.ProposedAt+g.Cfg.ProposalTTLH+1e-9 {
		return nil
	}
	return k
}

// OrderAccept accepts a proposal addressed to p. R-PACT-1
func (g *Game) OrderAccept(p, id int, text string) bool {
	k := g.answerable(p, id)
	if k == nil {
		return false
	}
	if g.Cfg.MaxPacts > 0 && (g.activePacts(p) >= g.Cfg.MaxPacts || g.activePacts(k.A) >= g.Cfg.MaxPacts) {
		return false // R-PACT-5: a party is at its limit; the proposal stays open
	}
	k.Status, k.StartedAt, k.EndsAt = PactActive, g.T, g.T+k.Hours
	g.addMessage(p, k.A, MsgAccept, k.ID, text)
	g.log("pact", "pact", k.ID, "a", k.A, "b", k.B, "status", k.Status, "ends_at", k.EndsAt)
	return true
}

// OrderReject turns down a proposal addressed to p. R-PACT-1
func (g *Game) OrderReject(p, id int, text string) bool {
	k := g.answerable(p, id)
	if k == nil {
		return false
	}
	k.Status = PactRejected
	g.addMessage(p, k.A, MsgReject, k.ID, text)
	return true
}

// OrderWithdraw gives notice on an active pact. R-PACT-3
func (g *Game) OrderWithdraw(p, id int, text string) bool {
	k := g.PactByID(id)
	if k == nil || k.Status != PactActive || !k.Party(p) || k.Withdrawn != None || !g.aliveP(p) {
		return false
	}
	k.Withdrawn = p
	k.EndsAt = math.Min(k.EndsAt, g.T+g.Cfg.PactNoticeH)
	g.addMessage(p, k.Other(p), MsgWithdraw, k.ID, text)
	g.log("pact_withdraw", "pact", k.ID, "by", p, "ends_at", k.EndsAt)
	return true
}

// activePacts counts p's active pacts (including ones under notice). R-PACT-5
func (g *Game) activePacts(p int) int {
	n := 0
	for _, k := range g.Pacts {
		if k.Status == PactActive && k.Party(p) {
			n++
		}
	}
	return n
}

// PactRoom is how many more pacts p may join (-1 = no limit). R-PACT-5
func (g *Game) PactRoom(p int) int {
	if g.Cfg.MaxPacts <= 0 {
		return -1
	}
	return max(0, g.Cfg.MaxPacts-g.activePacts(p))
}

// ActivePact returns the active pact between a and b, or nil.
func (g *Game) ActivePact(a, b int) *Pact {
	if a == b {
		return nil
	}
	for _, k := range g.Pacts {
		if k.Status == PactActive && k.Party(a) && k.Party(b) {
			return k
		}
	}
	return nil
}

func (g *Game) endPact(k *Pact, status string) {
	k.Status = status
	g.log("pact", "pact", k.ID, "a", k.A, "b", k.B, "status", status)
}

// breach handles a hostile act by p against q, ordered at orderedAt;
// intended says the target already belonged to q when ordered. It returns
// true when the act must be stopped (binding pacts). R-PACT-2, R-PACT-4
func (g *Game) breach(p, q int, orderedAt float64, intended bool, kv ...any) bool {
	k := g.ActivePact(p, q)
	if k == nil {
		return false
	}
	if g.Cfg.BindingPacts {
		return true
	}
	if !intended || orderedAt < k.StartedAt-1e-9 {
		return false
	}
	k.BrokenBy = p
	g.endPact(k, PactBroken)
	g.log("pact_broken", append([]any{"pact", k.ID, "by", p, "against", q}, kv...)...)
	return false
}

// pactUpkeep expires proposals and ends pacts. R-PACT-1, R-PACT-3
func (g *Game) pactUpkeep() {
	for _, k := range g.Pacts {
		dead := !g.Players[k.A].Alive || !g.Players[k.B].Alive
		switch k.Status {
		case PactProposed:
			if dead {
				g.endPact(k, PactCancelled)
			} else if g.T > k.ProposedAt+g.Cfg.ProposalTTLH+1e-9 {
				g.endPact(k, PactExpired)
			}
		case PactActive:
			if dead || g.T+1e-9 >= k.EndsAt {
				g.endPact(k, PactEnded)
			}
		}
	}
}

// messagesFor lists the messages p may read, oldest first, at most limit. R-MSG-1
func (g *Game) messagesFor(p, limit int) []Message {
	var out []Message
	for _, m := range g.Messages {
		if p == None || m.From == p || m.To == p || m.To == None {
			out = append(out, *m)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (g *Game) pactsFor(p int) []Pact {
	var out []Pact
	for _, k := range g.Pacts {
		if p == None || k.Party(p) {
			out = append(out, *k)
		}
	}
	return out
}

// pactStopsEncounter applies pacts to a meeting of two enemy ships. It
// returns true when they must not fight. R-PACT-2, R-PACT-4
func (g *Game) pactStopsEncounter(a, b *Ship) bool {
	var chaser, prey *Ship
	switch {
	case a.TargetShip == b.ID:
		chaser, prey = a, b
	case b.TargetShip == a.ID:
		chaser, prey = b, a
	}
	if chaser == nil { // head-on: never a breach; partners pass when binding
		return g.Cfg.BindingPacts && g.ActivePact(a.Owner, b.Owner) != nil
	}
	if g.breach(chaser.Owner, prey.Owner, chaser.OrderedAt, chaser.AimedAt == prey.Owner, "ship", prey.ID) {
		g.log("pact_bounce", "ship", chaser.ID, "player", chaser.Owner, "target_ship", prey.ID)
		g.redirectHome(chaser)
		return true
	}
	return false
}
