package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Puzzle and fixture tools. They edit a game's state directly, outside the
// rules, to build test positions (cmd/tidepuzzle's enhanced and extreme
// puzzles); normal play never calls them.

// EditPort sets a port's owner, crew and shield (clamped to 0..max).
func (g *Game) EditPort(id, owner, crew int, shield float64, shieldOn bool) error {
	if id < 0 || id >= len(g.Ports) {
		return fmt.Errorf("no port %d", id)
	}
	if owner != None && (owner < 0 || owner >= len(g.Players)) {
		return fmt.Errorf("no player %d", owner)
	}
	o := g.Ports[id]
	o.Owner, o.Crew, o.ShieldOn = owner, max(0, crew), shieldOn
	o.Shield = max(0, min(shield, g.MaxShield(o)))
	return nil
}

// SetPortShield sets a port's shield without the usual maximum (a fixture
// may need a fortified port beyond what masons would allow).
func (g *Game) SetPortShield(id int, shield float64, on bool) error {
	if id < 0 || id >= len(g.Ports) {
		return fmt.Errorf("no port %d", id)
	}
	g.Ports[id].Shield, g.Ports[id].ShieldOn = max(0, shield), on
	return nil
}

// AddSpecialist puts a new free specialist of kind, owned by owner, at a
// port and returns its ID.
func (g *Game) AddSpecialist(port int, kind string, owner int) (int, error) {
	if port < 0 || port >= len(g.Ports) {
		return 0, fmt.Errorf("no port %d", port)
	}
	if _, ok := defs[kind]; !ok || kind == SpCommodore {
		return 0, fmt.Errorf("kind %q can't be added", kind)
	}
	if owner < 0 || owner >= len(g.Players) {
		return 0, fmt.Errorf("no player %d", owner)
	}
	return g.addSpec(g.Ports[port], kind, owner).ID, nil
}

// RemoveSpecialist removes a free, non-Commodore specialist from a port.
func (g *Game) RemoveSpecialist(id int) error {
	for _, o := range g.Ports {
		for _, s := range o.Specs {
			if s.ID == id {
				if s.Kind == SpCommodore || !s.Free() {
					return fmt.Errorf("specialist %d can't be removed", id)
				}
				o.Specs = removeSpec(o.Specs, s)
				return nil
			}
		}
	}
	return fmt.Errorf("no specialist %d at a port", id)
}

// StateHash fingerprints the full game state (the unfogged observation,
// with pending launches): equal hashes mean the same position.
func (g *Game) StateHash() string {
	ob := g.Observe(None)
	b, _ := json.Marshal(struct {
		Ob      *Observation    `json:"ob"`
		Pending []pendingLaunch `json:"pending"`
		Pacts   []*Pact         `json:"pacts"`
	}{ob, func() []pendingLaunch {
		var out []pendingLaunch
		for _, p := range g.pending {
			out = append(out, *p)
		}
		return out
	}(), g.Pacts})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:12])
}

// OffersMade is how many hire offers player p has had so far: NextHire
// starts at first_hire_h and advances one hire period with each offer
// (R-HIRE-1). Hires can't exceed it.
func (g *Game) OffersMade(p int) int {
	if p < 0 || p >= len(g.Players) || g.Cfg.HirePeriodH <= 0 {
		return 0
	}
	n := (g.Players[p].NextHire - g.Cfg.FirstHireH) / g.Cfg.HirePeriodH
	return max(0, int(n+0.5))
}
