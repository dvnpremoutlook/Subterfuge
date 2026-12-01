// Package engine is the deterministic, headless Tidebound game engine.
// Every behaviour here is specified in spec/rules.md; comments name the rule.
//
// Time is in hours. The engine advances in fixed ticks (Config.TickH); inside
// a tick, arrivals and encounters are resolved in exact time order.
package engine

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
)

// Bot drives one seat.
type Bot interface {
	Setup(player int, rng *rand.Rand, cfg *Config)
	FirstCheckin() float64
	NextCheckin(t float64) float64 // hours until the next check-in
	ChooseHire(offers []string) string
	Act(obs *Observation, o *Orders)
}

// DeferredHirer is implemented by seats (humans) that answer hire offers later
// through Orders.Hire instead of ChooseHire.
type DeferredHirer interface{ DeferHire() bool }

// Game is one match.
type Game struct {
	Cfg            *Config
	Seed           int64
	T              float64
	W, H           float64
	Ports          []*Port
	Ships          []*Ship // alive ships, ascending id
	Players        []*Player
	Events         []Event
	Messages       []*Message // R-MSG-1
	Pacts          []*Pact    // R-PACT-1, id = index+1
	Snapshots      []*Observation
	SnapshotEveryH float64
	Result         *Result
	// RecordOrders makes every order a seat gives go to OrderLog, which
	// replays the game exactly (see NewReplay).
	RecordOrders bool
	OrderLog     []OrderRec

	shipByID    map[int]*Ship
	pending     []*pendingLaunch
	bots        []Bot
	nextCheckin []float64
	rng         *rand.Rand
	nextShip    int
	nextOrder   int
	nextSpec    int
	made        map[string]int // specialists ever created, by kind (a fast "none exist" check)
	// lookups is a cache for read-only phases (building an observation,
	// computing ship speeds between events): specialist counts per player
	// and the ports with a Boom Keeper. nil outside those phases.
	lookups  *lookupCache
	portDist []float64 // port-to-port distances, n×n, built at start (ports never move)
}

type lookupCache struct {
	global map[globalKey]int
	booms  []*Port // ports holding a free Boom Keeper of their owner
	boomOK bool
}

type globalKey struct {
	p    int
	kind string
}

// cached runs f with lookups cached; f must not change game state.
func (g *Game) cached(f func()) {
	if g.lookups != nil {
		f()
		return
	}
	g.lookups = &lookupCache{global: map[globalKey]int{}}
	defer func() { g.lookups = nil }()
	f()
}

// New creates a game on a generated map.
func New(bots []Bot, seed int64, cfg *Config, names []string) *Game {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	g := newGame(bots, seed, cfg, names)
	var homes [][]int
	g.W, g.H, g.Ports, homes = generate(cfg, len(bots), g.rng)
	for p, home := range homes {
		for k, id := range home {
			o := g.Ports[id]
			o.Shield = g.MaxShield(o) // R-MAP-3
			o.NextProduction = cfg.ShipyardPeriodH
			if k == 0 {
				g.addSpec(o, SpCommodore, p)
			} else if k <= cfg.StartGarrisons {
				o.Crew = cfg.StartCrew
			}
		}
	}
	g.start()
	return g
}

// Layout describes a hand-built starting position (used by scenarios).
type Layout struct {
	W, H  float64
	Ports []PortLayout
	Ore   []float64
}

// PortLayout is one port of a Layout. Nil Shield means "full if owned, else 0".
type PortLayout struct {
	X, Y     float64
	Kind     Kind
	Owner    int
	Crew     int
	Shield   *float64
	ShieldOn *bool
	Specs    []string
	Captives []string // specialists of Owner held captive by CaptiveOf
	CapOf    int
}

// NewFromLayout creates a game from a fixed layout.
func NewFromLayout(bots []Bot, seed int64, cfg *Config, names []string, l Layout) *Game {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	g := newGame(bots, seed, cfg, names)
	g.W, g.H = l.W, l.H
	for i, pl := range l.Ports {
		o := &Port{ID: i, X: pl.X, Y: pl.Y, Kind: pl.Kind, Owner: pl.Owner, Crew: pl.Crew, ShieldOn: true,
			NextProduction: cfg.ShipyardPeriodH, NextPayout: cfg.RigPayoutH}
		g.Ports = append(g.Ports, o)
		for _, k := range pl.Specs {
			g.addSpec(o, k, pl.Owner)
		}
		for _, k := range pl.Captives {
			s := g.addSpec(o, k, pl.CapOf)
			s.CaptiveOf = pl.Owner
		}
		if pl.ShieldOn != nil {
			o.ShieldOn = *pl.ShieldOn
		}
		switch {
		case pl.Shield != nil:
			o.Shield = *pl.Shield
		case pl.Owner != None:
			o.Shield = g.MaxShield(o)
		}
	}
	for p, ore := range l.Ore {
		if p < len(g.Players) {
			g.Players[p].Ore = ore
		}
	}
	g.start()
	return g
}

func newGame(bots []Bot, seed int64, cfg *Config, names []string) *Game {
	g := &Game{Cfg: cfg, Seed: seed, bots: bots, rng: rand.New(rand.NewSource(seed)),
		shipByID: map[int]*Ship{}, nextShip: 1, nextOrder: 1, nextSpec: 1}
	for p := range bots {
		name := fmt.Sprintf("P%d", p)
		if p < len(names) && names[p] != "" {
			name = names[p]
		}
		g.Players = append(g.Players, &Player{ID: p, Name: name, Alive: true,
			NextHire: cfg.FirstHireH, Backers: map[int]bool{}})
	}
	return g
}

func (g *Game) start() {
	g.buildPortDist()
	g.nextCheckin = make([]float64, len(g.bots))
	for p, b := range g.bots {
		b.Setup(p, rand.New(rand.NewSource(g.Seed*1000+int64(p))), g.Cfg)
		g.nextCheckin[p] = b.FirstCheckin()
	}
}

func (g *Game) addSpec(o *Port, kind string, owner int) *Specialist {
	if _, ok := defs[kind]; !ok {
		panic(fmt.Sprintf("unknown specialist %q", kind))
	}
	s := &Specialist{ID: g.nextSpec, Kind: kind, Owner: owner, CaptiveOf: None}
	g.nextSpec++
	if g.made == nil {
		g.made = map[string]int{}
	}
	g.made[kind]++
	o.Specs = append(o.Specs, s)
	if kind == SpCommodore && owner != None && owner < len(g.Players) {
		g.Players[owner].Commodore = s
	}
	return s
}

// ------------------------------------------------------------------ geometry

// Disp is the displacement from a to b, wrapped when the map wraps. R-MAP-1
func (g *Game) Disp(ax, ay, bx, by float64) (float64, float64) {
	dx, dy := bx-ax, by-ay
	if g.Cfg.Wrap {
		dx = wrapHalf(dx, g.W)
		dy = wrapHalf(dy, g.H)
	}
	return dx, dy
}

func wrapHalf(d, m float64) float64 {
	d = math.Mod(d+m/2, m)
	if d < 0 {
		d += m
	}
	return d - m/2
}

// Dist is the (wrapped) distance between two points.
func (g *Game) Dist(ax, ay, bx, by float64) float64 {
	dx, dy := g.Disp(ax, ay, bx, by)
	return math.Hypot(dx, dy)
}

// PortDist is the distance between two ports (from the table built when
// the game starts: ports never move, and the values are the same).
func (g *Game) PortDist(a, b int) float64 {
	if n := len(g.Ports); len(g.portDist) == n*n {
		return g.portDist[a*n+b]
	}
	A, B := g.Ports[a], g.Ports[b]
	return g.Dist(A.X, A.Y, B.X, B.Y)
}

// buildPortDist fills the port distance table.
func (g *Game) buildPortDist() {
	n := len(g.Ports)
	g.portDist = make([]float64, n*n)
	for a, A := range g.Ports {
		for b, B := range g.Ports {
			g.portDist[a*n+b] = g.Dist(A.X, A.Y, B.X, B.Y)
		}
	}
}

// ------------------------------------------------------------------ queries

// Owned lists a player's ports.
func (g *Game) Owned(p int) []*Port {
	var out []*Port
	for _, o := range g.Ports {
		if o.Owner == p {
			out = append(out, o)
		}
	}
	return out
}

func (g *Game) ownedCount(p int) int {
	n := 0
	for _, o := range g.Ports {
		if o.Owner == p {
			n++
		}
	}
	return n
}

// TotalCrew counts a player's crew in ports and on ships. R-PROD-1
func (g *Game) TotalCrew(p int) int {
	n := 0
	for _, o := range g.Ports {
		if o.Owner == p {
			n += o.Crew
		}
	}
	for _, s := range g.Ships {
		if s.Owner == p {
			n += s.Crew
		}
	}
	return n
}

// Backed reports whether anyone backs p. R-BACK-1
func (g *Game) Backed(p int) bool { return len(g.Players[p].Backers) > 0 }

// CrewCap is a player's crew cap. R-CAP-1, R-SPEC-QUARTERMASTER
func (g *Game) CrewCap(p int) int {
	reactors := 0
	for _, o := range g.Ports {
		if o.Owner == p && o.Kind == Reactor {
			reactors++
		}
	}
	c := g.Cfg.BaseCap + reactors*g.Cfg.ReactorCap
	if g.Backed(p) {
		c += g.Cfg.BackingCapBonus
	}
	c += g.countGlobal(p, SpQuartermaster) * int(param(SpQuartermaster, "cap"))
	return c
}

// OreRate is a player's ore income per payout cycle. R-ORE-1, R-SPEC-ASSAYER
func (g *Game) OreRate(p int) int {
	n := g.ownedCount(p)
	r := 0
	for _, o := range g.Ports {
		if o.Owner == p && o.Kind == Rig {
			r += n + countIn(o.Specs, p, SpAssayer)*int(param(SpAssayer, "ore"))
		}
	}
	return r
}

func (g *Game) nearestOwned(p int, x, y float64, except *Port) *Port {
	var best *Port
	bd := math.Inf(1)
	for _, o := range g.Ports {
		if o.Owner != p || o == except {
			continue
		}
		if d := g.Dist(x, y, o.X, o.Y); d < bd {
			best, bd = o, d
		}
	}
	return best
}

// ShipByID returns a live ship or nil.
func (g *Game) ShipByID(id int) *Ship { return g.shipByID[id] }

func (g *Game) log(typ string, kv ...any) {
	e := Event{"t": math.Round(g.T*1000) / 1000, "type": typ}
	for i := 0; i+1 < len(kv); i += 2 {
		e[kv[i].(string)] = kv[i+1]
	}
	g.Events = append(g.Events, e)
}

func (g *Game) commodorePort(p int) *Port {
	q := g.Players[p].Commodore
	if q == nil {
		return nil
	}
	for _, o := range g.Ports {
		if o.Owner == p {
			for _, s := range o.Specs {
				if s == q {
					return o
				}
			}
		}
	}
	return nil
}

// ------------------------------------------------------------------ orders

// OrderLaunch queues a launch. Exactly one of targetPort/targetShip is set
// (the other None). Returns the order id or 0 if rejected. R-LAUNCH-1, R-LAUNCH-3, R-SHIP-2
func (g *Game) OrderLaunch(p, src, crew, targetPort, targetShip int, specIDs []int, gift bool) int {
	if src < 0 || src >= len(g.Ports) || g.Ports[src].Owner != p || !g.Players[p].Alive {
		return 0
	}
	if (targetPort == None) == (targetShip == None) {
		return 0
	}
	if targetPort != None {
		if targetPort < 0 || targetPort >= len(g.Ports) || targetPort == src {
			return 0
		}
		if gift && g.Ports[targetPort].Owner == None {
			return 0
		}
		if !gift && g.Cfg.BindingPacts && g.ActivePact(p, g.Ports[targetPort].Owner) != nil { // R-PACT-4
			return 0
		}
	} else {
		t := g.shipByID[targetShip]
		if t == nil || t.Owner == p || gift || !g.shipVisibleTo(p, t) {
			return 0
		}
		if g.Cfg.BindingPacts && g.ActivePact(p, t.Owner) != nil { // R-PACT-4
			return 0
		}
	}
	id := g.nextOrder
	g.nextOrder++
	aimed := None
	if targetPort != None {
		aimed = g.Ports[targetPort].Owner
	} else {
		aimed = g.shipByID[targetShip].Owner
	}
	g.pending = append(g.pending, &pendingLaunch{ExecuteAt: g.T + g.Cfg.LaunchDelayH, Owner: p, Src: src,
		Crew: max(0, crew), SpecIDs: append([]int(nil), specIDs...), Gift: gift,
		TargetPort: targetPort, TargetShip: targetShip, OrderID: id, OrderedAt: g.T, AimedAt: aimed})
	return id
}

// CancelOrder removes a pending launch. R-LAUNCH-2
func (g *Game) CancelOrder(p, orderID int) bool {
	for i, pl := range g.pending {
		if pl.OrderID == orderID && pl.Owner == p {
			g.pending = append(g.pending[:i], g.pending[i+1:]...)
			return true
		}
	}
	return false
}

// OrderBuildRig converts a port into a rig. R-ORE-2
func (g *Game) OrderBuildRig(p, id int) bool {
	if id < 0 || id >= len(g.Ports) || !g.Players[p].Alive {
		return false
	}
	o := g.Ports[id]
	if o.Owner != p || o.Kind == Rig {
		return false
	}
	cost := g.RigCostFor(p)
	if o.Crew < cost {
		return false
	}
	o.Crew -= cost
	o.Kind = Rig
	o.Shield = math.Min(o.Shield, g.MaxShield(o))
	o.NextPayout = g.T + g.Cfg.RigPayoutH
	g.Players[p].RigsBuilt++
	g.log("build_rig", "player", p, "port", id, "cost", cost)
	return true
}

// OrderShield switches a port's shield. R-SHIELD-3
func (g *Game) OrderShield(p, id int, on bool) bool {
	if id < 0 || id >= len(g.Ports) || g.Ports[id].Owner != p {
		return false
	}
	g.Ports[id].ShieldOn = on
	return true
}

// OrderBack makes p back target. R-BACK-1
func (g *Game) OrderBack(p, target int) bool {
	if target == p || target < 0 || target >= len(g.Players) || !g.Players[p].Alive || !g.Players[target].Alive {
		return false
	}
	if g.Players[p].Ore-g.Players[target].Ore < g.Cfg.BackingGap {
		return false
	}
	g.Players[target].Backers[p] = true
	g.log("back", "player", p, "target", target)
	return true
}

// OrderHire answers an open hire offer ("" declines). R-HIRE-1
func (g *Game) OrderHire(p int, kind string) bool {
	pl := g.Players[p]
	if len(pl.Offers) == 0 {
		return false
	}
	offers := pl.Offers
	pl.Offers = nil
	if kind == "" {
		return true
	}
	at := g.commodorePort(p)
	if at == nil || !pl.Commodore.Free() || !contains(offers, kind) {
		return false
	}
	g.addSpec(at, kind, p)
	g.log("hire", "player", p, "kind", kind, "port", at.ID)
	return true
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ elimination

func (g *Game) commodoreCheck(specs []*Specialist) {
	for _, s := range specs {
		if s.Kind == SpCommodore && s.CaptiveOf != None && s.Owner != None {
			g.eliminate(s.Owner, fmt.Sprintf("commodore captured by P%d", s.CaptiveOf)) // R-ELIM-1
		}
	}
}

func (g *Game) eliminate(p int, why string) { // R-ELIM-3
	pl := g.Players[p]
	if !pl.Alive {
		return
	}
	pl.Alive = false
	pl.EliminatedAt = g.T
	pl.Backers = map[int]bool{}
	pl.Offers = nil
	kept := g.pending[:0]
	for _, x := range g.pending {
		if x.Owner != p {
			kept = append(kept, x)
		}
	}
	g.pending = kept
	g.log("eliminated", "player", p, "why", why)
}

// transferPort hands a port to a new owner. R-PROD-2, R-ORE-1, R-ORE-3, R-COMBAT-8
func (g *Game) transferPort(o *Port, to int) {
	old := o.Owner
	if old != None && o.Kind == Rig {
		lost := g.Players[old].Ore * g.Cfg.RigLossFraction
		g.Players[old].Ore -= lost
		g.log("rig_lost", "player", old, "port", o.ID, "ore_lost", math.Round(lost*100)/100)
	}
	o.Owner = to
	o.NextProduction = g.T + g.Cfg.ShipyardPeriodH
	o.NextPayout = g.T + g.Cfg.RigPayoutH
	for _, s := range o.Specs {
		if s.CaptiveOf != None && s.CaptiveOf == old {
			if s.Owner == to {
				s.CaptiveOf = None
			} else {
				s.CaptiveOf = to
			}
		}
	}
	g.log("capture", "port", o.ID, "kind", string(o.Kind), "from", old, "to", to)
}

// sendHome lands vessel-less specialists at the owner's nearest port. R-COMBAT-5
func (g *Game) sendHome(specs []*Specialist, owner int, x, y float64, except *Port) bool {
	if len(specs) == 0 {
		return true
	}
	home := g.nearestOwned(owner, x, y, except)
	if home == nil {
		return false
	}
	home.Specs = append(home.Specs, specs...)
	return true
}

func (g *Game) removeShip(s *Ship) {
	delete(g.shipByID, s.ID)
	for i, x := range g.Ships {
		if x == s {
			g.Ships = append(g.Ships[:i], g.Ships[i+1:]...)
			return
		}
	}
}

func (g *Game) redirectHome(s *Ship) {
	home := g.nearestOwned(s.Owner, s.X, s.Y, nil)
	if home == nil {
		g.removeShip(s)
		return
	}
	s.TargetShip = None
	s.TargetPort = home.ID
	s.Src = None
	s.Length = g.Dist(s.X, s.Y, home.X, home.Y)
	s.Progress = 0
}

// ------------------------------------------------------------------ arrivals

func (g *Game) arrive(s *Ship) {
	o := g.Ports[s.TargetPort]
	if !s.Gift && o.Owner != None && o.Owner != s.Owner && g.breach(s.Owner, o.Owner, s.OrderedAt, s.AimedAt == o.Owner, "port", o.ID) { // R-PACT-2, R-PACT-4
		g.log("pact_bounce", "ship", s.ID, "player", s.Owner, "port", o.ID)
		g.redirectHome(s)
		return
	}
	g.removeShip(s)
	if s.Gift && o.Owner != None { // R-GIFT-1
		o.Crew += s.Crew
		for _, x := range s.Specs {
			if x.Free() && x.Kind != SpCommodore {
				x.Owner = o.Owner
			}
		}
		o.Specs = append(o.Specs, s.Specs...)
		g.log("gift", "from", s.Owner, "to", o.Owner, "port", o.ID, "crew", s.Crew)
		return
	}
	if o.Owner == s.Owner { // R-ARRIVE-1
		o.Crew += s.Crew
		o.Specs = append(o.Specs, s.Specs...)
		g.log("arrive", "ship", s.ID, "player", s.Owner, "port", o.ID, "crew", s.Crew)
		return
	}
	if o.Owner == None { // R-ARRIVE-2, R-SHIELD-4
		o.Crew = s.Crew
		o.Specs = append(o.Specs, s.Specs...)
		o.Shield = 0
		g.transferPort(o, s.Owner)
		return
	}
	// R-ARRIVE-3
	att := &side{owner: s.Owner, crew: s.Crew, specs: s.Specs, attacker: true}
	dfn := &side{owner: o.Owner, crew: o.Crew, specs: o.Specs}
	defender := o.Owner
	out := g.combat(att, dfn, true, o.ShieldOn, o.Shield)
	if o.ShieldOn {
		o.Shield = math.Max(0, out.shield)
	}
	winner := defender
	if out.winner == 0 {
		winner = s.Owner
	}
	g.log("combat", "port", o.ID, "attacker", s.Owner, "defender", defender,
		"att", s.Crew, "dfn", o.Crew, "winner", winner)
	o.Specs = pruneDead(append(append([]*Specialist(nil), o.Specs...), s.Specs...))
	for _, x := range out.escaped {
		o.Specs = removeSpec(o.Specs, x)
	}
	if out.winner == 0 {
		o.Crew = att.crew
		g.transferPort(o, s.Owner)
		if !g.sendHome(out.escaped, defender, o.X, o.Y, o) {
			for _, x := range out.escaped { // nowhere to flee: captured after all
				x.CaptiveOf = s.Owner
				o.Specs = append(o.Specs, x)
			}
		} else if len(out.escaped) > 0 {
			g.log("escape", "player", defender, "port", o.ID, "count", len(out.escaped))
		}
	} else {
		o.Crew = dfn.crew
	}
	g.commodoreCheck(o.Specs)
}

func (g *Game) shipVsShip(a, b *Ship) {
	if a.Gift && b.Gift { // R-GIFT-2
		return
	}
	if a.Gift || b.Gift {
		gs, other := a, b
		if b.Gift {
			gs, other = b, a
		}
		gs.Owner = other.Owner
		for _, x := range gs.Specs {
			if x.Kind != SpCommodore && x.Free() {
				x.Owner = other.Owner
			}
		}
		gs.Gift = false
		g.redirectHome(gs)
		g.log("gift_taken", "to", other.Owner, "crew", gs.Crew)
		return
	}
	A := &side{owner: a.Owner, crew: a.Crew, specs: a.Specs}
	B := &side{owner: b.Owner, crew: b.Crew, specs: b.Specs}
	out := g.combat(A, B, false, false, 0)
	winner := None
	switch out.winner {
	case 0:
		winner = a.Owner
	case 1:
		winner = b.Owner
	}
	g.log("ship_combat", "a", a.Owner, "b", b.Owner, "a_crew", a.Crew, "b_crew", b.Crew, "winner", winner,
		"x", math.Round(b.X*10)/10, "y", math.Round(b.Y*10)/10)
	a.Specs, b.Specs = pruneDead(a.Specs), pruneDead(b.Specs)
	if out.winner == -1 { // R-COMBAT-5
		for _, s := range []*Ship{a, b} {
			g.removeShip(s)
			g.sendHome(s.Specs, s.Owner, s.X, s.Y, nil)
		}
		return
	}
	ws, ls, w := a, b, A
	if out.winner == 1 {
		ws, ls, w = b, a, B
	}
	ws.Crew = w.crew
	g.removeShip(ls)
	var captives, free []*Specialist
	for _, x := range ls.Specs {
		if x.CaptiveOf != None {
			captives = append(captives, x)
		} else {
			free = append(free, x)
		}
	}
	g.sendHome(free, ls.Owner, ls.X, ls.Y, nil)
	g.sendHome(captives, ws.Owner, ws.X, ws.Y, nil) // R-COMBAT-6
	g.commodoreCheck(captives)
	if ws.TargetShip == ls.ID { // R-SHIP-2
		g.redirectHome(ws)
	}
}

// ------------------------------------------------------------------ tick phases

func (g *Game) launchPending() {
	var due, rest []*pendingLaunch
	for _, x := range g.pending {
		if x.ExecuteAt <= g.T+1e-9 {
			due = append(due, x)
		} else {
			rest = append(rest, x)
		}
	}
	g.pending = rest
	for _, pl := range due {
		o := g.Ports[pl.Src]
		if o.Owner != pl.Owner || !g.Players[pl.Owner].Alive {
			continue
		}
		n := min(pl.Crew, o.Crew)
		var specs []*Specialist
		for _, x := range o.Specs {
			if x.Owner == pl.Owner && x.Free() && containsInt(pl.SpecIDs, x.ID) {
				specs = append(specs, x)
			}
		}
		if n == 0 && len(specs) == 0 {
			continue
		}
		if pl.TargetShip != None && g.shipByID[pl.TargetShip] == nil {
			continue
		}
		o.Crew -= n
		for _, x := range specs {
			o.Specs = removeSpec(o.Specs, x)
		}
		s := &Ship{ID: g.nextShip, Owner: pl.Owner, Crew: n, Specs: specs, X: o.X, Y: o.Y, Gift: pl.Gift,
			TargetPort: pl.TargetPort, TargetShip: pl.TargetShip, Src: o.ID, LaunchedAt: g.T,
			OrderedAt: pl.OrderedAt, AimedAt: pl.AimedAt}
		g.nextShip++
		if s.TargetPort != None {
			s.Length = g.PortDist(o.ID, s.TargetPort)
		}
		g.Ships = append(g.Ships, s)
		g.shipByID[s.ID] = s
		g.log("launch", "ship", s.ID, "player", pl.Owner, "src", o.ID, "to", pl.TargetPort,
			"intercept", pl.TargetShip, "crew", n, "gift", pl.Gift, "order", pl.OrderID)
	}
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

type transitEvent struct {
	tau  float64
	kind int // 0 encounter, 1 arrival
	a, b int // ship ids; b = 0 for arrival
}

func (g *Game) transit(dt float64) {
	var evs []transitEvent
	speed := map[int]float64{}
	g.cached(func() {
		for _, s := range g.Ships {
			speed[s.ID] = g.ShipSpeed(s)
		}
	})
	for _, s := range g.Ships {
		v := speed[s.ID]
		if s.TargetPort != None {
			if tau := (s.Length - s.Progress) / v; tau <= dt {
				evs = append(evs, transitEvent{tau, 1, s.ID, 0})
			}
		} else if t := g.shipByID[s.TargetShip]; t != nil && !shipImmune(t) && !shipImmune(s) {
			d := g.Dist(s.X, s.Y, t.X, t.Y)
			if d <= (v+speed[t.ID])*dt {
				evs = append(evs, transitEvent{d / (v + speed[t.ID]), 0, s.ID, t.ID})
			}
		}
	}
	// R-SHIP-1: opposite ships on the same route meet head-on.
	type route struct{ a, b int }
	byRoute := map[route][]*Ship{}
	for _, s := range g.Ships {
		if s.Src != None && s.TargetPort != None && !shipImmune(s) {
			byRoute[route{s.Src, s.TargetPort}] = append(byRoute[route{s.Src, s.TargetPort}], s)
		}
	}
	for r, list := range byRoute {
		if r.a > r.b {
			continue
		}
		for _, s1 := range list {
			for _, s2 := range byRoute[route{r.b, r.a}] {
				if s1.Owner == s2.Owner {
					continue
				}
				gap := s1.Length - s1.Progress - s2.Progress
				tau := math.Max(0, gap/(speed[s1.ID]+speed[s2.ID]))
				if tau <= dt {
					evs = append(evs, transitEvent{tau, 0, s1.ID, s2.ID})
				}
			}
		}
	}
	sort.Slice(evs, func(i, j int) bool {
		if evs[i].tau != evs[j].tau {
			return evs[i].tau < evs[j].tau
		}
		if evs[i].kind != evs[j].kind {
			return evs[i].kind < evs[j].kind
		}
		if evs[i].a != evs[j].a {
			return evs[i].a < evs[j].a
		}
		return evs[i].b < evs[j].b
	})
	for _, e := range evs {
		sa := g.shipByID[e.a]
		if sa == nil {
			continue
		}
		if e.kind == 1 {
			if sa.TargetPort != None {
				g.arrive(sa)
			}
			continue
		}
		sb := g.shipByID[e.b]
		if sb == nil || sa.Owner == sb.Owner {
			continue
		}
		if !sa.Gift && !sb.Gift && g.pactStopsEncounter(sa, sb) {
			continue
		}
		g.shipVsShip(sa, sb)
	}
	// move survivors (moving a ship changes no other ship's speed, so the
	// speeds can be read from the cache)
	moving := map[int]float64{}
	g.cached(func() {
		for _, s := range g.Ships {
			moving[s.ID] = g.ShipSpeed(s)
		}
	})
	for _, s := range append([]*Ship(nil), g.Ships...) {
		if g.shipByID[s.ID] == nil {
			continue
		}
		step := moving[s.ID] * dt
		var dx, dy, f float64
		if s.TargetPort != None {
			o := g.Ports[s.TargetPort]
			dx, dy = g.Disp(s.X, s.Y, o.X, o.Y)
			rem := s.Length - s.Progress
			f = 1
			if rem > 1e-9 {
				f = math.Min(1, step/rem)
			}
			s.Progress += step
		} else {
			t := g.shipByID[s.TargetShip]
			if t == nil || shipImmune(t) {
				g.redirectHome(s)
				continue
			}
			dx, dy = g.Disp(s.X, s.Y, t.X, t.Y)
			d := math.Hypot(dx, dy)
			f = 1
			if d > 1e-9 {
				f = math.Min(1, step/d)
			}
		}
		s.X = posMod(s.X+dx*f, g.W, g.Cfg.Wrap)
		s.Y = posMod(s.Y+dy*f, g.H, g.Cfg.Wrap)
	}
}

func posMod(v, m float64, wrap bool) float64 {
	if !wrap {
		return v
	}
	v = math.Mod(v, m)
	if v < 0 {
		v += m
	}
	return v
}

func (g *Game) economy(dt float64) {
	t1 := g.T + dt
	for _, o := range g.Ports {
		p := o.Owner
		if p == None || !g.Players[p].Alive { // R-PROD-2
			continue
		}
		// shields. R-SHIELD-2, R-SPEC-LAMPLIGHTER
		mx := g.MaxShield(o)
		if o.ShieldOn && o.Shield < mx {
			rate := mx / g.Cfg.ShieldRechargeH
			if g.hasGlobal(p, SpLamplighter) {
				rate *= param(SpLamplighter, "recharge_mult")
			}
			o.Shield = math.Min(mx, o.Shield+rate*dt)
		}
		// production. R-PROD-1, R-BACK-1, R-SPEC-SHIPWRIGHT, R-SPEC-RECRUITER
		for o.NextProduction <= t1 {
			o.NextProduction += g.Cfg.ShipyardPeriodH
			batch := 0
			if o.Kind == Shipyard {
				batch = g.Cfg.ShipyardBatch + countIn(o.Specs, p, SpShipwright)*int(param(SpShipwright, "bonus"))
				if g.Backed(p) {
					batch += g.Cfg.BackingBatchBonus
				}
			} else {
				batch = countIn(o.Specs, p, SpRecruiter) * int(param(SpRecruiter, "crew"))
			}
			if batch > 0 && g.TotalCrew(p) < g.CrewCap(p) {
				o.Crew += batch
			}
		}
		// ore. R-ORE-1
		for o.Kind == Rig && o.NextPayout <= t1 {
			o.NextPayout += g.Cfg.RigPayoutH
			pay := g.ownedCount(p) + countIn(o.Specs, p, SpAssayer)*int(param(SpAssayer, "ore"))
			g.Players[p].Ore += float64(pay)
		}
	}
}

func (g *Game) hiring() { // R-HIRE-1
	for p, pl := range g.Players {
		if !pl.Alive || g.T+1e-9 < pl.NextHire || pl.Commodore == nil {
			continue
		}
		at := g.commodorePort(p)
		if at == nil || !pl.Commodore.Free() {
			continue
		}
		pl.NextHire += g.Cfg.HirePeriodH
		perm := g.rng.Perm(len(hireable))
		k := min(g.Cfg.HireOffers, len(hireable))
		offers := make([]string, k)
		for i := 0; i < k; i++ {
			offers[i] = hireable[perm[i]]
		}
		bot := g.bots[p]
		if d, ok := bot.(DeferredHirer); ok && d.DeferHire() {
			pl.Offers = offers
			g.log("offer", "player", p, "offers", offers)
			continue
		}
		pl.Offers = offers
		choice := bot.ChooseHire(offers)
		g.rec(OrderRec{P: p, Op: "choose", Kind: choice})
		if choice != "" {
			g.OrderHire(p, choice)
		} else {
			pl.Offers = nil
		}
	}
}

func (g *Game) backing() { // R-BACK-1
	for _, pl := range g.Players {
		for f := range pl.Backers {
			if !g.Players[f].Alive || g.Players[f].Ore-pl.Ore < g.Cfg.BackingGap {
				delete(pl.Backers, f)
			}
		}
	}
}

func (g *Game) checkEnd() *Result {
	for p, pl := range g.Players { // R-ELIM-2
		if !pl.Alive || g.ownedCount(p) > 0 {
			continue
		}
		hasShip := false
		for _, s := range g.Ships {
			if s.Owner == p {
				hasShip = true
				break
			}
		}
		if !hasShip {
			g.eliminate(p, "no ports")
		}
	}
	var alive []int
	top := None
	for p, pl := range g.Players {
		if pl.Alive {
			alive = append(alive, p)
			if top == None || pl.Ore > g.Players[top].Ore {
				top = p
			}
		}
	}
	switch {
	case top != None && g.Players[top].Ore >= g.Cfg.VictoryOre: // R-WIN-1
		return g.result(top, "ore")
	case len(alive) == 1 && len(g.Players) > 1: // R-WIN-2
		return g.result(alive[0], "last_standing")
	case len(alive) == 0:
		return g.result(None, "no_survivors")
	case g.T >= g.Cfg.MaxHours-1e-9: // R-WIN-3
		return g.result(top, "timeout")
	}
	return nil
}

func (g *Game) result(winner int, reason string) *Result {
	r := &Result{Winner: winner, Reason: reason, Hours: math.Round(g.T*100) / 100}
	for p, pl := range g.Players {
		r.Ore = append(r.Ore, math.Round(pl.Ore*100)/100)
		r.Ports = append(r.Ports, g.ownedCount(p))
		r.Alive = append(r.Alive, pl.Alive)
	}
	if g.Result == nil {
		g.log("game_over", "winner", winner, "reason", reason)
	}
	return r
}

func (g *Game) runBots() {
	for p, b := range g.bots {
		if !g.Players[p].Alive || g.T+1e-9 < g.nextCheckin[p] {
			continue
		}
		var obs *Observation
		if bl, ok := b.(interface{ Blind() bool }); ok && bl.Blind() {
			obs = &Observation{T: g.T, Me: p, g: g} // replay seats only need the time
		} else {
			obs = g.Observe(p)
		}
		b.Act(obs, &Orders{g: g, p: p})
		g.nextCheckin[p] = g.T + b.NextCheckin(g.T)
	}
}

// Step advances one tick. R-TIME-1
func (g *Game) Step() *Result {
	if g.Result != nil {
		return g.Result
	}
	dt := g.Cfg.TickH
	g.runBots()
	g.launchPending()
	g.transit(dt)
	g.economy(dt)
	g.T = math.Round((g.T+dt)*1e9) / 1e9
	g.hiring()
	g.backing()
	g.pactUpkeep()
	if g.SnapshotEveryH > 0 && math.Mod(g.T+1e-9, g.SnapshotEveryH) < dt {
		g.Snapshots = append(g.Snapshots, g.Observe(None))
	}
	g.Result = g.checkEnd()
	return g.Result
}

// Run plays to the end.
func (g *Game) Run() *Result {
	for g.Result == nil {
		g.Step()
	}
	return g.Result
}

// PendingFor lists a player's queued launches.
func (g *Game) PendingFor(p int) []pendingLaunch {
	var out []pendingLaunch
	for _, x := range g.pending {
		if x.Owner == p {
			out = append(out, *x)
		}
	}
	return out
}

// Orders is the per-player order handle given to bots.
type Orders struct {
	g *Game
	p int
}

// OrdersFor returns an order handle for player p (used by the server/UI).
func (g *Game) OrdersFor(p int) *Orders { return &Orders{g: g, p: p} }

func (o *Orders) Launch(src, target, crew int, specIDs []int, gift bool) int {
	o.g.rec(OrderRec{P: o.p, Op: "launch", Src: src, Target: target, Crew: crew, Specs: specIDs, Gift: gift})
	return o.g.OrderLaunch(o.p, src, crew, target, None, specIDs, gift)
}
func (o *Orders) Intercept(src, shipID, crew int, specIDs []int) int {
	o.g.rec(OrderRec{P: o.p, Op: "intercept", Src: src, Target: shipID, Crew: crew, Specs: specIDs})
	return o.g.OrderLaunch(o.p, src, crew, None, shipID, specIDs, false)
}
func (o *Orders) Cancel(orderID int) bool {
	o.g.rec(OrderRec{P: o.p, Op: "cancel", Target: orderID})
	return o.g.CancelOrder(o.p, orderID)
}
func (o *Orders) BuildRig(port int) bool {
	o.g.rec(OrderRec{P: o.p, Op: "rig", Target: port})
	return o.g.OrderBuildRig(o.p, port)
}
func (o *Orders) Shield(port int, on bool) bool {
	o.g.rec(OrderRec{P: o.p, Op: "shield", Target: port, On: on})
	return o.g.OrderShield(o.p, port, on)
}
func (o *Orders) Back(player int) bool {
	o.g.rec(OrderRec{P: o.p, Op: "back", Target: player})
	return o.g.OrderBack(o.p, player)
}
func (o *Orders) Hire(kind string) bool {
	o.g.rec(OrderRec{P: o.p, Op: "hire", Kind: kind})
	return o.g.OrderHire(o.p, kind)
}

// Say sends a message (to == None broadcasts). R-MSG-1
func (o *Orders) Say(to int, text string) int {
	o.g.rec(OrderRec{P: o.p, Op: "say", Target: to, Text: text})
	return o.g.OrderSay(o.p, to, text)
}

// Propose offers a peace pact. R-PACT-1
func (o *Orders) Propose(to int, hours float64, text string) int {
	o.g.rec(OrderRec{P: o.p, Op: "propose", Target: to, Hours: hours, Text: text})
	return o.g.OrderPropose(o.p, to, hours, text)
}
func (o *Orders) Accept(pact int, text string) bool {
	o.g.rec(OrderRec{P: o.p, Op: "accept", Target: pact, Text: text})
	return o.g.OrderAccept(o.p, pact, text)
}
func (o *Orders) Reject(pact int, text string) bool {
	o.g.rec(OrderRec{P: o.p, Op: "reject", Target: pact, Text: text})
	return o.g.OrderReject(o.p, pact, text)
}
func (o *Orders) Withdraw(pact int, text string) bool {
	o.g.rec(OrderRec{P: o.p, Op: "withdraw", Target: pact, Text: text})
	return o.g.OrderWithdraw(o.p, pact, text)
}

// Player is the seat these orders are for.
func (o *Orders) Player() int { return o.p }
