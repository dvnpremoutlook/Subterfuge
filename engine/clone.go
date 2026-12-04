package engine

import "math/rand"

// Clone returns an independent copy of a running game for counterfactual
// rollouts: "what happens if I do X now?". The copy shares nothing mutable
// with the original. It gets fresh bots (all of them check in at once) and
// its own random stream from seed, so rollouts are plausible futures rather
// than replays of the original's randomness. Event history, messages'
// history and snapshots are not needed for that and are left out or shared
// read-only (messages never change once sent).
func (g *Game) Clone(seed int64, bots []Bot) *Game {
	if len(bots) != len(g.Players) {
		panic("Clone: need one bot per seat")
	}
	cfg := *g.Cfg
	c := &Game{Cfg: &cfg, Seed: seed, T: g.T, W: g.W, H: g.H, bots: bots,
		rng: rand.New(rand.NewSource(seed)), shipByID: map[int]*Ship{},
		nextShip: g.nextShip, nextOrder: g.nextOrder, nextSpec: g.nextSpec, made: map[string]int{},
		portDist: g.portDist} // read-only: ports never move
	for k, n := range g.made {
		c.made[k] = n
	}
	if g.Result != nil {
		r := *g.Result
		c.Result = &r
	}
	specs := map[*Specialist]*Specialist{}
	cp := func(list []*Specialist) []*Specialist {
		if list == nil {
			return nil
		}
		out := make([]*Specialist, len(list))
		for i, s := range list {
			n := specs[s]
			if n == nil {
				v := *s
				n = &v
				specs[s] = n
			}
			out[i] = n
		}
		return out
	}
	for _, o := range g.Ports {
		v := *o
		v.Specs = cp(o.Specs)
		c.Ports = append(c.Ports, &v)
	}
	for _, s := range g.Ships {
		v := *s
		v.Specs = cp(s.Specs)
		c.Ships = append(c.Ships, &v)
		c.shipByID[v.ID] = &v
	}
	for _, p := range g.Players {
		v := *p
		v.Backers = make(map[int]bool, len(p.Backers))
		for k, b := range p.Backers {
			v.Backers[k] = b
		}
		v.Offers = append([]string(nil), p.Offers...)
		if p.Commodore != nil {
			v.Commodore = cp([]*Specialist{p.Commodore})[0]
		}
		c.Players = append(c.Players, &v)
	}
	c.Messages = append([]*Message(nil), g.Messages...)
	for _, k := range g.Pacts {
		v := *k
		c.Pacts = append(c.Pacts, &v)
	}
	for _, pl := range g.pending {
		v := *pl
		v.SpecIDs = append([]int(nil), pl.SpecIDs...)
		c.pending = append(c.pending, &v)
	}
	c.nextCheckin = make([]float64, len(bots))
	for p, b := range bots {
		b.Setup(p, rand.New(rand.NewSource(seed*1000+int64(p))), c.Cfg)
		c.nextCheckin[p] = c.T
	}
	return c
}

// Reseed replaces the game's own random stream (hire offers and anything
// else the engine draws), so continuations of one position can differ.
// Diagnostics only: ordinary games never call it.
func (g *Game) Reseed(seed int64) { g.rng = rand.New(rand.NewSource(seed)) }
