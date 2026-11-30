package engine

import (
	"fmt"
	"math"
	"sort"

	"tidebound/spec"
)

// Specialist kind ids. They must match spec/specialists.json.
const (
	SpCommodore     = "commodore"
	SpGunner        = "gunner"
	SpBoardingMstr  = "boarding_master"
	SpBosun         = "bosun"
	SpBreacher      = "breacher"
	SpFireship      = "fireship"
	SpMarine        = "marine"
	SpWarden        = "warden"
	SpWindcaller    = "windcaller"
	SpCartographer  = "cartographer"
	SpCourier       = "courier"
	SpTidewright    = "tidewright"
	SpShipwright    = "shipwright"
	SpQuartermaster = "quartermaster"
	SpProspector    = "prospector"
	SpAssayer       = "assayer"
	SpRecruiter     = "recruiter"
	SpRansomer      = "ransomer"
	SpMason         = "mason"
	SpLamplighter   = "lamplighter"
	SpBoomKeeper    = "boom_keeper"
	SpLookout       = "lookout"
	SpSignalman     = "signalman"
	SpSmokeRunner   = "smoke_runner"
	SpAgitator      = "agitator"
)

var (
	defs     = map[string]spec.SpecialistDef{}
	hireable []string
)

func init() {
	for _, d := range spec.Specialists() {
		defs[d.ID] = d
		if d.Hireable {
			hireable = append(hireable, d.ID)
		}
	}
	sort.Strings(hireable)
	for _, k := range []string{SpCommodore, SpGunner, SpBoardingMstr, SpBosun, SpBreacher, SpFireship,
		SpMarine, SpWarden, SpWindcaller, SpCartographer, SpCourier, SpTidewright, SpShipwright,
		SpQuartermaster, SpProspector, SpAssayer, SpRecruiter, SpRansomer, SpMason, SpLamplighter,
		SpBoomKeeper, SpLookout, SpSignalman, SpSmokeRunner, SpAgitator} {
		if _, ok := defs[k]; !ok {
			panic(fmt.Sprintf("engine implements %q but spec/specialists.json does not define it", k))
		}
	}
}

// Def returns the spec entry for a specialist kind.
func Def(kind string) (spec.SpecialistDef, bool) { d, ok := defs[kind]; return d, ok }

// Hireable returns the sorted list of hireable kinds.
func Hireable() []string { return append([]string(nil), hireable...) }

func param(kind, key string) float64 { return defs[kind].Param(key) }

// countIn counts free specialists of kind owned by owner in a list.
func countIn(list []*Specialist, owner int, kind string) int {
	n := 0
	for _, s := range list {
		if s.Kind == kind && s.Owner == owner && s.Free() {
			n++
		}
	}
	return n
}

func hasIn(list []*Specialist, owner int, kind string) bool { return countIn(list, owner, kind) > 0 }

// countGlobal counts a player's free specialists of kind at their ports and
// on their ships. R-SPEC-0 ("global").
func (g *Game) countGlobal(p int, kind string) int {
	if p == None || g.made[kind] == 0 { // none of this kind was ever created
		return 0
	}
	if c := g.lookups; c != nil {
		k := globalKey{p, kind}
		if n, ok := c.global[k]; ok {
			return n
		}
		n := g.countGlobalScan(p, kind)
		c.global[k] = n
		return n
	}
	return g.countGlobalScan(p, kind)
}

func (g *Game) countGlobalScan(p int, kind string) int {
	n := 0
	for _, o := range g.Ports {
		if o.Owner == p {
			n += countIn(o.Specs, p, kind)
		}
	}
	for _, s := range g.Ships {
		if s.Owner == p {
			n += countIn(s.Specs, p, kind)
		}
	}
	return n
}

func (g *Game) hasGlobal(p int, kind string) bool { return g.countGlobal(p, kind) > 0 }

// ShipSpeed is a ship's current speed in units/hour. R-MOVE-1
func (g *Game) ShipSpeed(s *Ship) float64 {
	m := 1.0
	if hasIn(s.Specs, s.Owner, SpWindcaller) {
		m = math.Max(m, param(SpWindcaller, "speed"))
	}
	if hasIn(s.Specs, s.Owner, SpCourier) && s.TargetPort != None && g.Ports[s.TargetPort].Owner == s.Owner {
		m = math.Max(m, param(SpCourier, "speed"))
	}
	if g.hasGlobal(s.Owner, SpCartographer) {
		m *= param(SpCartographer, "speed")
	}
	r := param(SpBoomKeeper, "radius")
	for _, o := range g.boomPorts() {
		if o.Owner != s.Owner && g.Dist(s.X, s.Y, o.X, o.Y) <= r {
			m *= param(SpBoomKeeper, "speed")
			break
		}
	}
	return g.Cfg.ShipSpeed * m
}

// MaxShield is a port's maximum shield. R-SHIELD-1, R-SPEC-MASON
func (g *Game) MaxShield(o *Port) float64 {
	return float64(g.Cfg.BaseMaxShield(o.Kind)) +
		float64(countIn(o.Specs, o.Owner, SpMason))*param(SpMason, "shield")
}

// Sonar is a port's sonar radius. R-FOG-1, R-SPEC-LOOKOUT, R-SPEC-SIGNALMAN
func (g *Game) Sonar(o *Port) float64 {
	r := g.Cfg.SonarRadius
	if hasIn(o.Specs, o.Owner, SpLookout) {
		r += param(SpLookout, "sonar")
	}
	if g.hasGlobal(o.Owner, SpSignalman) {
		r += param(SpSignalman, "sonar")
	}
	return r
}

// RigCostFor is what player p pays for their next rig. R-ORE-2, R-SPEC-PROSPECTOR
func (g *Game) RigCostFor(p int) int {
	c := g.Cfg.RigCost(g.Players[p].RigsBuilt)
	if g.hasGlobal(p, SpProspector) {
		c = int(math.Floor(float64(c) * param(SpProspector, "cost_mult")))
	}
	return c
}

func shipImmune(s *Ship) bool { return hasIn(s.Specs, s.Owner, SpTidewright) } // R-SPEC-TIDEWRIGHT

// boomPorts lists owned ports holding their owner's free Boom Keeper, in
// port order (cached in read-only phases).
func (g *Game) boomPorts() []*Port {
	if g.made[SpBoomKeeper] == 0 {
		return nil
	}
	if c := g.lookups; c != nil && c.boomOK {
		return c.booms
	}
	var out []*Port
	for _, o := range g.Ports {
		if o.Owner != None && hasIn(o.Specs, o.Owner, SpBoomKeeper) {
			out = append(out, o)
		}
	}
	if c := g.lookups; c != nil {
		c.booms, c.boomOK = out, true
	}
	return out
}
