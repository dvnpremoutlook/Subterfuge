package puzzle

import (
	"fmt"
	"math"
	"math/rand"
	"sort"

	"tidebound/engine"
)

// Mode is what the oracle knows about the defenders: visible uses only the
// acting player's observation (what defines a puzzle's answers: no hidden
// information); full uses the true state (a diagnostic upper bound).
type Mode string

const (
	Visible Mode = "visible"
	Full    Mode = "full"
)

// FightAt is the fight of player actor launching from its port src at port
// dst in game g as it stands, with the defenders as mode knows them.
// Eligible specialists: the actor's free combat and attacking specialists
// at src not already in a pending launch (never the Commodore). Crew that
// may be sent: src's crew less what pending launches from src will take.
func FightAt(g *engine.Game, actor, src, dst int, mode Mode) (Fight, error) {
	ob := g.Observe(actor)
	if src < 0 || src >= len(ob.Ports) || dst < 0 || dst >= len(ob.Ports) {
		return Fight{}, fmt.Errorf("bad ports %d, %d", src, dst)
	}
	sp := ob.Ports[src]
	if sp.Owner != actor {
		return Fight{}, fmt.Errorf("port %d isn't player %d's", src, actor)
	}
	reserved := map[int]bool{}
	pendingCrew := 0
	for _, pl := range ob.Pending {
		for _, id := range pl.SpecIDs {
			reserved[id] = true
		}
		if pl.Src == src {
			pendingCrew += pl.Crew
		}
	}
	f := Fight{Source: src, Target: dst, Avail: max(0, sp.Crew-pendingCrew)}
	specs := append([]engine.SpecView(nil), sp.Specs...)
	sort.Slice(specs, func(i, j int) bool { return specs[i].ID < specs[j].ID })
	for _, s := range specs {
		if s.Owner == actor && !s.Captive && s.Kind != engine.SpCommodore && !reserved[s.ID] && fighter(s.Kind) {
			f.SpecIDs, f.Kinds = append(f.SpecIDs, s.ID), append(f.Kinds, s.Kind)
		}
	}
	switch mode {
	case Visible:
		dp := ob.Ports[dst]
		if !dp.Visible {
			return Fight{}, fmt.Errorf("port %d isn't visible to player %d", dst, actor)
		}
		f.DefCrew, f.ShieldOn, f.Shield = dp.Crew, dp.ShieldOn, dp.Shield
		for _, s := range dp.Specs {
			if s.Owner == dp.Owner && !s.Captive {
				f.DefKinds = append(f.DefKinds, s.Kind)
			}
		}
	default:
		tr := g.Observe(engine.None).Ports[dst]
		f.DefCrew, f.ShieldOn, f.Shield = tr.Crew, tr.ShieldOn, tr.Shield
		for _, s := range tr.Specs {
			if s.Owner == tr.Owner && !s.Captive {
				f.DefKinds = append(f.DefKinds, s.Kind)
			}
		}
	}
	sort.Strings(f.DefKinds)
	// the defenders when the ship arrives, from what's known now: a shield
	// that is on recharges toward its maximum, and a shipyard produces a
	// batch each period (counted as many times as can fall in the trip, an
	// upper bound). Faster ships (windcaller, courier) would arrive sooner.
	trip := travelH(g, src, dst)
	f.TravelH, f.DefCrewNow, f.ShieldNow = trip, f.DefCrew, f.Shield
	view := ob.Ports[dst]
	if mode == Full {
		view = g.Observe(engine.None).Ports[dst]
	}
	if f.ShieldOn && f.Shield < view.MaxShield && g.Cfg.ShieldRechargeH > 0 {
		f.Shield = math.Min(view.MaxShield, f.Shield+view.MaxShield/g.Cfg.ShieldRechargeH*trip)
	}
	if view.Kind == engine.Shipyard && g.Cfg.ShipyardPeriodH > 0 {
		f.DefCrew += g.Cfg.ShipyardBatch * int(math.Ceil(trip/g.Cfg.ShipyardPeriodH))
	}
	return f, nil
}

// idle is a seat that does nothing (continuations: "opponents idle").
type idle struct{}

func (idle) Setup(int, *rand.Rand, *engine.Config)   {}
func (idle) FirstCheckin() float64                   { return math.Inf(1) }
func (idle) NextCheckin(float64) float64             { return 1e9 }
func (idle) ChooseHire([]string) string              { return "" }
func (idle) Act(*engine.Observation, *engine.Orders) {}

// launcher gives a fixed set of launches at its first check-in, then idles.
type launcher struct {
	plans []Launch
	ids   []int // order ids given
	done  bool
}

// Launch is one order: crew and specialists from Src to Target.
type Launch struct {
	Src     int   `json:"src"`
	Target  int   `json:"target"`
	Crew    int   `json:"crew"`
	SpecIDs []int `json:"spec_ids,omitempty"`
}

func (l *launcher) Setup(int, *rand.Rand, *engine.Config) {}
func (l *launcher) FirstCheckin() float64                 { return 0 }
func (l *launcher) NextCheckin(float64) float64           { return 1e9 }
func (l *launcher) ChooseHire([]string) string            { return "" }
func (l *launcher) Act(_ *engine.Observation, o *engine.Orders) {
	if l.done {
		return
	}
	l.done = true
	for _, p := range l.plans {
		l.ids = append(l.ids, o.Launch(p.Src, p.Target, p.Crew, p.SpecIDs, false))
	}
}

// Continuation is what happened when launches were played forward.
type Continuation struct {
	Accepted  bool    `json:"accepted"`  // every order was accepted by the engine
	Captured  []bool  `json:"captured"`  // each launch's target held by the actor at the end
	Hours     float64 `json:"hours"`     // simulated
	Seed      int64   `json:"seed"`      // the clone's random stream
	Opponents string  `json:"opponents"` // what the other seats did
}

// Verify plays launches by actor forward from g on an isolated clone, every
// other seat idle (orders already pending still execute), until every ship
// has arrived (or horizon hours), and reports whether each target ended in
// the actor's hands. A continuation is one future, not a proof against
// every opponent reply.
func Verify(g *engine.Game, actor int, launches []Launch, seed int64, horizon float64) Continuation {
	bots := make([]engine.Bot, len(g.Players))
	for i := range bots {
		bots[i] = idle{}
	}
	l := &launcher{plans: launches}
	bots[actor] = l
	c := g.Clone(seed, bots)
	start := c.T
	c.Step() // the actor checks in at once
	out := Continuation{Accepted: true, Seed: seed, Opponents: "idle (pending orders still execute)"}
	for _, id := range l.ids {
		if id == 0 {
			out.Accepted = false
		}
	}
	for c.Result == nil && c.T-start < horizon {
		inFlight := false
		for _, s := range c.Ships {
			if s.Owner == actor {
				inFlight = true
			}
		}
		for _, p := range c.PendingFor(actor) {
			_ = p
			inFlight = true
		}
		if !inFlight && c.T > start+c.Cfg.LaunchDelayH+c.Cfg.TickH {
			break
		}
		c.Step()
	}
	out.Hours = c.T - start
	for _, p := range launches {
		out.Captured = append(out.Captured, c.Ports[p.Target].Owner == actor)
	}
	return out
}

// travelH is the base travel time between two ports plus the launch delay.
func travelH(g *engine.Game, a, b int) float64 {
	return g.PortDist(a, b)/g.Cfg.ShipSpeed + g.Cfg.LaunchDelayH
}
