package engine

import (
	"math"
	"math/rand"
	"sort"
)

// OrderRec is one order a seat gave, as it reached the engine. With the
// game's seed, config and seat count, the full list of a game's OrderRecs is
// enough to replay it exactly (R-TIME-2): see NewReplay.
//
// Ops: launch, intercept, cancel, rig, shield, back, hire (a deferred answer
// through Orders), say, propose, accept, reject, withdraw, and choose (the
// answer to a hire offer the engine asked for; Kind "" declines).
type OrderRec struct {
	T      float64 `json:"t"`
	P      int     `json:"p"`
	Op     string  `json:"op"`
	Src    int     `json:"src,omitempty"`
	Target int     `json:"target,omitempty"` // port, player, ship or pact, by op
	Crew   int     `json:"crew,omitempty"`
	Specs  []int   `json:"specs,omitempty"`
	Gift   bool    `json:"gift,omitempty"`
	On     bool    `json:"on,omitempty"`
	Hours  float64 `json:"hours,omitempty"`
	Kind   string  `json:"kind,omitempty"`
	Text   string  `json:"text,omitempty"`
}

// rec appends to the order log when recording is on.
func (g *Game) rec(r OrderRec) {
	if g.RecordOrders {
		r.T = g.T
		g.OrderLog = append(g.OrderLog, r)
	}
}

// apply replays one recorded order through the normal order paths.
func (o *Orders) apply(r OrderRec) {
	switch r.Op {
	case "launch":
		o.Launch(r.Src, r.Target, r.Crew, r.Specs, r.Gift)
	case "intercept":
		o.Intercept(r.Src, r.Target, r.Crew, r.Specs)
	case "cancel":
		o.Cancel(r.Target)
	case "rig":
		o.BuildRig(r.Target)
	case "shield":
		o.Shield(r.Target, r.On)
	case "back":
		o.Back(r.Target)
	case "hire":
		o.Hire(r.Kind)
	case "say":
		o.Say(r.Target, r.Text)
	case "propose":
		o.Propose(r.Target, r.Hours, r.Text)
	case "accept":
		o.Accept(r.Target, r.Text)
	case "reject":
		o.Reject(r.Target, r.Text)
	case "withdraw":
		o.Withdraw(r.Target, r.Text)
	}
}

// ReplayBot plays back one seat's recorded orders: it checks in exactly when
// the original seat gave orders and answers hire offers as it did.
type ReplayBot struct {
	orders []OrderRec // this seat's orders except "choose", in time order
	hires  []string   // this seat's hire answers, in order
	i, h   int
	tick   float64
}

// NewReplayBots splits a game's order log into one replay seat per player.
func NewReplayBots(players int, log []OrderRec) []Bot {
	bots := make([]*ReplayBot, players)
	for p := range bots {
		bots[p] = &ReplayBot{}
	}
	for _, r := range log {
		if r.P < 0 || r.P >= players {
			continue
		}
		b := bots[r.P]
		if r.Op == "choose" {
			b.hires = append(b.hires, r.Kind)
		} else {
			b.orders = append(b.orders, r)
		}
	}
	out := make([]Bot, players)
	for p, b := range bots {
		sort.SliceStable(b.orders, func(i, j int) bool { return b.orders[i].T < b.orders[j].T })
		out[p] = b
	}
	return out
}

// Append adds orders recorded after the bot was built (a live game).
func (b *ReplayBot) Append(rs ...OrderRec) {
	for _, r := range rs {
		if r.Op == "choose" {
			b.hires = append(b.hires, r.Kind)
		} else {
			b.orders = append(b.orders, r)
		}
	}
}

func (b *ReplayBot) Setup(_ int, _ *rand.Rand, cfg *Config) { b.tick = cfg.TickH }

func (b *ReplayBot) next() float64 {
	if b.i < len(b.orders) {
		return b.orders[b.i].T
	}
	return math.Inf(1)
}

func (b *ReplayBot) FirstCheckin() float64 {
	if n := b.next(); !math.IsInf(n, 1) {
		return n
	}
	return 0
}

// NextCheckin returns the time to the next recorded order. With none left it
// checks back every tick, so orders appended later (live games) are picked up.
func (b *ReplayBot) NextCheckin(t float64) float64 {
	if n := b.next(); !math.IsInf(n, 1) {
		return math.Max(0, n-t)
	}
	return b.tick
}

// Blind tells the engine this seat needs no observation (it only reads the time).
func (b *ReplayBot) Blind() bool { return true }

func (b *ReplayBot) ChooseHire([]string) string {
	if b.h < len(b.hires) {
		b.h++
		return b.hires[b.h-1]
	}
	return ""
}

func (b *ReplayBot) Act(obs *Observation, o *Orders) {
	for b.i < len(b.orders) && b.orders[b.i].T <= obs.T+1e-6 {
		o.apply(b.orders[b.i])
		b.i++
	}
}

// NewReplay rebuilds a recorded game: same seed, config and seat names, with
// every seat played back from the order log. Step or Run it like any game.
func NewReplay(seed int64, cfg *Config, names []string, log []OrderRec) *Game {
	return New(NewReplayBots(len(names), log), seed, cfg, names)
}
