package engine

import "math"

// SpecView is a visible specialist.
type SpecView struct {
	ID      int    `json:"id"`
	Kind    string `json:"kind"`
	Owner   int    `json:"owner"`
	Captive bool   `json:"captive"`
}

// PortView is what one player sees of a port. R-FOG-1
type PortView struct {
	ID        int        `json:"id"`
	X         float64    `json:"x"`
	Y         float64    `json:"y"`
	Kind      Kind       `json:"kind"`
	Owner     int        `json:"owner"`
	Visible   bool       `json:"visible"`
	Crew      int        `json:"crew"`
	Shield    float64    `json:"shield"`
	MaxShield float64    `json:"max_shield"`
	ShieldOn  bool       `json:"shield_on"`
	Sonar     float64    `json:"sonar,omitempty"`
	Specs     []SpecView `json:"specs,omitempty"`
}

// ShipView is a visible ship.
type ShipView struct {
	ID         int        `json:"id"`
	Owner      int        `json:"owner"`
	X          float64    `json:"x"`
	Y          float64    `json:"y"`
	Crew       int        `json:"crew"`
	Gift       bool       `json:"gift"`
	TargetPort int        `json:"target_port"`
	TargetShip int        `json:"target_ship"`
	ETA        float64    `json:"eta"` // hours, -1 when chasing a ship
	Speed      float64    `json:"speed"`
	Specs      []SpecView `json:"specs,omitempty"`
}

// PlayerView is public information about a player.
type PlayerView struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Ore      float64 `json:"ore"`
	Alive    bool    `json:"alive"`
	Ports    int     `json:"ports"`
	OreRate  int     `json:"ore_rate"`
	BackedBy []int   `json:"backed_by"`
}

// Observation is one player's fogged view (Me == None: full, unfogged view).
type Observation struct {
	T         float64         `json:"t"`
	Me        int             `json:"me"`
	W         float64         `json:"w"`
	H         float64         `json:"h"`
	Wrap      bool            `json:"wrap"`
	Ports     []PortView      `json:"ports"`
	Ships     []ShipView      `json:"ships"`
	Players   []PlayerView    `json:"players"`
	Cap       int             `json:"cap"`
	TotalCrew int             `json:"total_crew"`
	RigCost   int             `json:"rig_cost"`
	ShipSpeed float64         `json:"ship_speed"`
	Offers    []string        `json:"offers,omitempty"`
	Pending   []pendingLaunch `json:"pending,omitempty"`
	NextHire  float64         `json:"next_hire"`
	Result    *Result         `json:"result,omitempty"`
	Messages  []Message       `json:"messages,omitempty"` // R-MSG-1, newest last
	TextLeft  int             `json:"text_budget_left"`   // R-MSG-3
	PactRoom  int             `json:"pact_room"`          // R-PACT-5: more pacts p may join (-1 = no limit)
	Pacts     []Pact          `json:"pacts,omitempty"`    // R-PACT-1
	g         *Game
}

// ObsMessages caps how many recent messages an observation carries.
var ObsMessages = 80

// Dist is the distance between two ports.
func (o *Observation) Dist(a, b int) float64 { return o.g.PortDist(a, b) }

// TravelH is the base travel time between two ports.
func (o *Observation) TravelH(a, b int) float64 { return o.Dist(a, b) / o.ShipSpeed }

// Mine lists the observer's ports.
func (o *Observation) Mine() []PortView {
	var out []PortView
	for _, p := range o.Ports {
		if p.Owner == o.Me {
			out = append(out, p)
		}
	}
	return out
}

func (g *Game) seenBy(p int, x, y, within float64) bool {
	for _, o := range g.Ports {
		if o.Owner != p {
			continue
		}
		r := g.Sonar(o)
		if within > 0 {
			r = math.Min(r, within)
		}
		if g.Dist(x, y, o.X, o.Y) <= r {
			return true
		}
	}
	return false
}

// shipVisibleTo applies R-FOG-1 and R-SPEC-SMOKE_RUNNER.
func (g *Game) shipVisibleTo(p int, s *Ship) bool {
	if p == None || s.Owner == p {
		return true
	}
	within := 0.0
	if hasIn(s.Specs, s.Owner, SpSmokeRunner) {
		within = param(SpSmokeRunner, "reveal_radius")
	}
	return g.seenBy(p, s.X, s.Y, within)
}

func specViews(list []*Specialist, filter func(*Specialist) bool) []SpecView {
	var out []SpecView
	for _, s := range list {
		if s.Dead || !filter(s) {
			continue
		}
		out = append(out, SpecView{s.ID, s.Kind, s.Owner, s.CaptiveOf != None})
	}
	return out
}

// Observe builds player p's view (None = full view).
func (g *Game) Observe(p int) (ob *Observation) {
	g.cached(func() { ob = g.observe(p) })
	return ob
}

func (g *Game) observe(p int) *Observation {
	ob := &Observation{T: g.T, Me: p, W: g.W, H: g.H, Wrap: g.Cfg.Wrap, ShipSpeed: g.Cfg.ShipSpeed,
		Result: g.Result, g: g}
	signal := p != None && g.hasGlobal(p, SpSignalman)
	for _, o := range g.Ports {
		mine := p == None || o.Owner == p
		vis := mine || g.seenBy(p, o.X, o.Y, 0)
		v := PortView{ID: o.ID, X: o.X, Y: o.Y, Kind: o.Kind, Owner: o.Owner, Visible: vis}
		if vis {
			v.Crew, v.Shield, v.ShieldOn = o.Crew, math.Round(o.Shield*100)/100, o.ShieldOn
			v.MaxShield = g.MaxShield(o)
		}
		if mine && o.Owner != None {
			v.Sonar = g.Sonar(o)
			v.Specs = specViews(o.Specs, func(*Specialist) bool { return true })
		} else if vis && signal { // R-SPEC-SIGNALMAN
			v.Specs = specViews(o.Specs, func(s *Specialist) bool { return s.Free() })
		} else if vis {
			v.Specs = specViews(o.Specs, func(s *Specialist) bool { return s.Owner == p })
		}
		ob.Ports = append(ob.Ports, v)
	}
	for _, s := range g.Ships {
		if !g.shipVisibleTo(p, s) {
			continue
		}
		sv := ShipView{ID: s.ID, Owner: s.Owner, X: s.X, Y: s.Y, Crew: s.Crew, Gift: s.Gift,
			TargetPort: s.TargetPort, TargetShip: s.TargetShip, ETA: -1, Speed: g.ShipSpeed(s)}
		if s.TargetPort != None {
			sv.ETA = (s.Length - s.Progress) / sv.Speed
		}
		if p == None || s.Owner == p || signal {
			sv.Specs = specViews(s.Specs, func(*Specialist) bool { return true })
		}
		ob.Ships = append(ob.Ships, sv)
	}
	for q, pl := range g.Players {
		pv := PlayerView{ID: q, Name: pl.Name, Ore: math.Round(pl.Ore*100) / 100, Alive: pl.Alive,
			Ports: g.ownedCount(q), OreRate: g.OreRate(q), BackedBy: []int{}}
		for f := 0; f < len(g.Players); f++ {
			if pl.Backers[f] {
				pv.BackedBy = append(pv.BackedBy, f)
			}
		}
		ob.Players = append(ob.Players, pv)
	}
	if p != None {
		ob.Cap, ob.TotalCrew, ob.RigCost = g.CrewCap(p), g.TotalCrew(p), g.RigCostFor(p)
		ob.Offers = append([]string(nil), g.Players[p].Offers...)
		ob.Pending = g.PendingFor(p)
		ob.NextHire = g.Players[p].NextHire
		ob.TextLeft = g.TextBudgetLeft(p)
		ob.PactRoom = g.PactRoom(p)
	}
	ob.Messages = g.messagesFor(p, ObsMessages)
	ob.Pacts = g.pactsFor(p)
	return ob
}
