// Package bots holds example AI players.
package bots

import (
	"math"
	"math/rand"
	"sort"

	"tidebound/engine"
)

// Base provides default check-in timing and hiring for bots.
type Base struct {
	Me           int
	Rng          *rand.Rand
	Cfg          *engine.Config
	CheckinH     float64
	JitterH      float64
	FirstCheckH  float64
	HirePrefs    []string // preferred hires, best first; empty = random
	DeclineHires bool
}

func (b *Base) Setup(p int, rng *rand.Rand, cfg *engine.Config) {
	b.Me, b.Rng, b.Cfg = p, rng, cfg
	if b.CheckinH == 0 {
		b.CheckinH = 4
	}
	if b.JitterH == 0 {
		b.JitterH = 1
	}
}
func (b *Base) FirstCheckin() float64 { return b.FirstCheckH }
func (b *Base) NextCheckin(float64) float64 {
	return math.Max(0.25, b.CheckinH+(b.Rng.Float64()*2-1)*b.JitterH)
}
func (b *Base) ChooseHire(offers []string) string {
	if b.DeclineHires || len(offers) == 0 {
		return ""
	}
	for _, pref := range b.HirePrefs {
		for _, o := range offers {
			if o == pref {
				return o
			}
		}
	}
	return offers[b.Rng.Intn(len(offers))]
}

// Passive never moves and never hires.
type Passive struct{ Base }

func NewPassive() *Passive                               { return &Passive{Base{DeclineHires: true}} }
func (*Passive) Act(*engine.Observation, *engine.Orders) {}

// Random launches random ships half the time.
type Random struct{ Base }

func NewRandom() *Random { return &Random{} }

func (b *Random) Act(obs *engine.Observation, o *engine.Orders) {
	var mine []engine.PortView
	for _, p := range obs.Mine() {
		if p.Crew > 5 {
			mine = append(mine, p)
		}
	}
	if len(mine) == 0 || b.Rng.Float64() < 0.5 {
		return
	}
	src := mine[b.Rng.Intn(len(mine))]
	tgt := obs.Ports[b.Rng.Intn(len(obs.Ports))]
	if tgt.ID == src.ID {
		return
	}
	o.Launch(src.ID, tgt.ID, 1+b.Rng.Intn(src.Crew), nil, false)
}

// Greedy expands to the cheapest visible targets, defends against visible
// incoming ships and builds rigs once it holds enough ports.
type Greedy struct {
	Base
	Reserve    int     // crew kept at home
	Margin     int     // attack overkill
	RigAt      int     // ports owned before it starts building rigs
	Aggression float64 // 0..1 chance to consider attacking players
	rigSite    int
}

// NewGreedy returns the standard greedy bot.
func NewGreedy() *Greedy {
	return &Greedy{Base: Base{HirePrefs: []string{
		engine.SpQuartermaster, engine.SpShipwright, engine.SpGunner, engine.SpMason,
		engine.SpBosun, engine.SpProspector, engine.SpLookout, engine.SpWindcaller}},
		Reserve: 8, Margin: 4, RigAt: 8, Aggression: 0.7, rigSite: -1}
}

// NewAggro attacks players more.
func NewAggro() *Greedy {
	b := NewGreedy()
	b.Aggression, b.Margin, b.RigAt = 1.0, 2, 10
	b.HirePrefs = []string{engine.SpGunner, engine.SpFireship, engine.SpBosun, engine.SpBreacher,
		engine.SpAgitator, engine.SpWindcaller, engine.SpCartographer}
	return b
}

// NewMiner builds rigs early and attacks rarely.
func NewMiner() *Greedy {
	b := NewGreedy()
	b.Aggression, b.RigAt, b.Reserve = 0.3, 6, 15
	b.HirePrefs = []string{engine.SpProspector, engine.SpAssayer, engine.SpMason, engine.SpLamplighter,
		engine.SpQuartermaster, engine.SpBoomKeeper, engine.SpWarden}
	return b
}

func hasSpec(p engine.PortView, kind string) bool {
	for _, s := range p.Specs {
		if s.Kind == kind && !s.Captive {
			return true
		}
	}
	return false
}

func (b *Greedy) Act(obs *engine.Observation, o *engine.Orders) {
	me := obs.Me
	mine := map[int]engine.PortView{}
	var ids []int
	for _, p := range obs.Mine() {
		mine[p.ID] = p
		ids = append(ids, p.ID)
	}
	if len(mine) == 0 {
		return
	}
	sort.Ints(ids)
	avail := map[int]int{}
	for id, p := range mine {
		avail[id] = p.Crew
	}
	byDist := func(to int) []int {
		out := append([]int(nil), ids...)
		sort.SliceStable(out, func(i, j int) bool { return obs.Dist(out[i], to) < obs.Dist(out[j], to) })
		return out
	}

	// 1) defend against visible hostile ships
	for _, s := range obs.Ships {
		if s.Owner == me || s.Gift {
			continue
		}
		p, ok := mine[s.TargetPort]
		if !ok {
			continue
		}
		need := s.Crew - int(p.Shield) - p.Crew + 1
		if need <= 0 {
			avail[p.ID] = max(0, avail[p.ID]-s.Crew+int(p.Shield))
			continue
		}
		for _, src := range byDist(p.ID) {
			if src == p.ID || avail[src] <= b.Reserve {
				continue
			}
			if s.ETA >= 0 && obs.TravelH(src, p.ID)+0.2 > s.ETA {
				continue
			}
			send := min(avail[src]-b.Reserve, need)
			o.Launch(src, p.ID, send, nil, false)
			avail[src] -= send
			need -= send
			if need <= 0 {
				break
			}
		}
		avail[p.ID] = 0
	}

	// 2) build a rig
	if len(mine) >= b.RigAt {
		reactors, yards := 0, 0
		for _, p := range mine {
			switch p.Kind {
			case engine.Reactor:
				reactors++
			case engine.Shipyard:
				yards++
			}
		}
		prefer := engine.Shipyard
		if (obs.Cap-obs.TotalCrew > 60 || yards <= 2) && reactors > 1 {
			prefer = engine.Reactor
		}
		var cands []int
		for _, id := range ids {
			p := mine[id]
			if p.Kind != engine.Rig && !hasSpec(p, engine.SpCommodore) && avail[id] >= obs.RigCost+b.Reserve {
				cands = append(cands, id)
			}
		}
		if len(cands) > 0 {
			sort.SliceStable(cands, func(i, j int) bool {
				pi, pj := mine[cands[i]].Kind != prefer, mine[cands[j]].Kind != prefer
				if pi != pj {
					return !pi
				}
				return avail[cands[i]] > avail[cands[j]]
			})
			if o.BuildRig(cands[0]) {
				avail[cands[0]] -= obs.RigCost
				b.rigSite = -1
			}
		} else {
			site := b.rigSite
			if p, ok := mine[site]; !ok || p.Kind == engine.Rig {
				site = -1
				best := -1
				for _, pass := range []bool{true, false} {
					for _, id := range ids {
						p := mine[id]
						if p.Kind == engine.Rig || hasSpec(p, engine.SpCommodore) || (pass && p.Kind != prefer) {
							continue
						}
						if site == -1 || avail[id] > best {
							site, best = id, avail[id]
						}
					}
					if site != -1 {
						break
					}
				}
				b.rigSite = site
			}
			if site != -1 {
				need := obs.RigCost + b.Reserve - avail[site]
				for _, src := range byDist(site) {
					if need <= 0 {
						break
					}
					spare := avail[src] - 2*b.Reserve
					if src == site || spare <= 0 {
						continue
					}
					send := min(spare, need)
					o.Launch(src, site, send, nil, false)
					avail[src] -= send
					need -= send
				}
			}
		}
	}

	// 3) expand / attack
	type target struct {
		score float64
		id    int
		need  int
	}
	var targets []target
	for _, p := range obs.Ports {
		if p.Owner == me {
			continue
		}
		if p.Owner != engine.None && (!p.Visible || b.Rng.Float64() > b.Aggression) {
			continue
		}
		near := byDist(p.ID)[0]
		d := obs.Dist(near, p.ID)
		def := 0
		if p.Owner != engine.None {
			def = p.Crew + int(p.Shield)
			if p.Kind == engine.Shipyard {
				def += int(6*(d/obs.ShipSpeed)/8) + 6
			}
		}
		need := def + 1
		if p.Owner != engine.None {
			need += b.Margin
		}
		bonus := 1.0
		if p.Kind == engine.Rig {
			bonus = 0.6
		}
		targets = append(targets, target{float64(need) * (d + 5) * bonus, p.ID, need})
	}
	sort.SliceStable(targets, func(i, j int) bool {
		if targets[i].score != targets[j].score {
			return targets[i].score < targets[j].score
		}
		return targets[i].id < targets[j].id
	})
	committed := map[int]bool{}
	for _, s := range obs.Ships {
		if s.Owner == me {
			committed[s.TargetPort] = true
		}
	}
	for _, pl := range obs.Pending {
		committed[pl.TargetPort] = true
	}
	for i, t := range targets {
		if i >= 6 {
			break
		}
		if committed[t.id] {
			continue
		}
		for _, src := range byDist(t.id) {
			if avail[src]-b.Reserve >= t.need {
				o.Launch(src, t.id, t.need, nil, false)
				avail[src] -= t.need
				break
			}
		}
	}
}

// Factories maps bot names to constructors.
var Factories = map[string]func() engine.Bot{
	"greedy":       func() engine.Bot { return NewGreedy() },
	"greedy-aggro": func() engine.Bot { return NewAggro() },
	"greedy-miner": func() engine.Bot { return NewMiner() },
	"random":       func() engine.Bot { return NewRandom() },
	"passive":      func() engine.Bot { return NewPassive() },
}

// Names lists the known bot names, sorted.
func Names() []string {
	var out []string
	for k := range Factories {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
