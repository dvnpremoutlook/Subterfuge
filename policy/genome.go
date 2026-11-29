// Package policy is the tactical layer: a parameterised bot whose knobs (a
// Genome) can be tuned by search, and which takes Intents (allies, targets)
// from a diplomacy layer. Any number of genomes can coexist, so the policy
// adds styles of play rather than collapsing them into one.
package policy

import (
	"encoding/json"
	"math"
	"math/rand"

	"tidebound/engine"
)

// Genome is every tunable knob of the policy. The zero value is not useful;
// start from DefaultGenome.
type Genome struct {
	Reserve     float64 `json:"reserve"`      // crew kept at each port
	Margin      float64 `json:"margin"`       // overkill when attacking a player
	RigAt       float64 `json:"rig_at"`       // ports owned before building rigs
	Aggression  float64 `json:"aggression"`   // 0..1 chance to consider a player's port each check-in
	PlayerBias  float64 `json:"player_bias"`  // >1 prefers player ports over dormant ones
	LeaderFocus float64 `json:"leader_focus"` // >1 prefers the ore leader's ports
	RigTarget   float64 `json:"rig_target"`   // score multiplier for enemy rigs (<1 = preferred)
	DistBias    float64 `json:"dist_bias"`    // added to distance when scoring targets
	MaxTargets  float64 `json:"max_targets"`  // targets considered per check-in
	TrustAllies float64 `json:"trust_allies"` // 0..1 chance to ignore an ally's incoming ship
	Noise       float64 `json:"noise"`        // log-normal jitter on target scores (variability)
	CheckinH    float64 `json:"checkin_h"`    // hours between check-ins
	// HireWeights ranks specialists; missing kinds weigh 0.
	HireWeights map[string]float64 `json:"hire_weights"`
}

// DefaultGenome reproduces the hand-written greedy bot.
func DefaultGenome() Genome {
	g := Genome{Reserve: 8, Margin: 4, RigAt: 8, Aggression: 0.7, PlayerBias: 1, LeaderFocus: 1,
		RigTarget: 0.6, DistBias: 5, MaxTargets: 6, TrustAllies: 0, Noise: 0, CheckinH: 4,
		HireWeights: map[string]float64{}}
	prefs := []string{engine.SpQuartermaster, engine.SpShipwright, engine.SpGunner, engine.SpMason,
		engine.SpBosun, engine.SpProspector, engine.SpLookout, engine.SpWindcaller}
	for i, k := range prefs {
		g.HireWeights[k] = float64(len(prefs) - i)
	}
	return g
}

// bounds clamp each numeric knob during search.
var bounds = map[string][2]float64{
	"reserve": {0, 40}, "margin": {0, 20}, "rig_at": {3, 16}, "aggression": {0, 1},
	"player_bias": {0.2, 5}, "leader_focus": {0.2, 5}, "rig_target": {0.2, 3}, "dist_bias": {0, 30},
	"max_targets": {1, 12}, "trust_allies": {0, 1}, "noise": {0, 1}, "checkin_h": {1, 10},
}

func (g *Genome) knobs() map[string]*float64 {
	return map[string]*float64{
		"reserve": &g.Reserve, "margin": &g.Margin, "rig_at": &g.RigAt, "aggression": &g.Aggression,
		"player_bias": &g.PlayerBias, "leader_focus": &g.LeaderFocus, "rig_target": &g.RigTarget,
		"dist_bias": &g.DistBias, "max_targets": &g.MaxTargets, "trust_allies": &g.TrustAllies,
		"noise": &g.Noise, "checkin_h": &g.CheckinH,
	}
}

// Clone deep-copies a genome.
func (g Genome) Clone() Genome {
	c := g
	c.HireWeights = map[string]float64{}
	for k, v := range g.HireWeights {
		c.HireWeights[k] = v
	}
	return c
}

// Mutate returns a copy with each knob perturbed by a fraction sigma of its
// range, plus a shuffle of some hire weights.
func (g Genome) Mutate(rng *rand.Rand, sigma float64) Genome {
	c := g.Clone()
	for name, p := range c.knobs() {
		if rng.Float64() < 0.5 {
			continue
		}
		b := bounds[name]
		*p = clamp(*p+rng.NormFloat64()*sigma*(b[1]-b[0]), b[0], b[1])
	}
	for _, k := range engine.Hireable() {
		if rng.Float64() < 0.25 {
			c.HireWeights[k] = clamp(c.HireWeights[k]+rng.NormFloat64()*sigma*10, -10, 10)
		}
	}
	return c
}

// Crossover mixes two genomes knob by knob.
func Crossover(a, b Genome, rng *rand.Rand) Genome {
	c := a.Clone()
	bk := b.knobs()
	for name, p := range c.knobs() {
		if rng.Float64() < 0.5 {
			*p = *bk[name]
		}
	}
	for _, k := range engine.Hireable() {
		if rng.Float64() < 0.5 {
			c.HireWeights[k] = b.HireWeights[k]
		}
	}
	return c
}

// Random draws a genome uniformly within bounds.
func Random(rng *rand.Rand) Genome {
	g := DefaultGenome()
	for name, p := range g.knobs() {
		b := bounds[name]
		*p = b[0] + rng.Float64()*(b[1]-b[0])
	}
	for _, k := range engine.Hireable() {
		g.HireWeights[k] = rng.Float64()*20 - 10
	}
	return g
}

// ChooseHire picks the highest positive-weighted offer; if none is positive
// it picks at random among offers weighing above -5 (matching the greedy
// bot's fallback), and declines if every offer weighs -5 or less.
func (g *Genome) ChooseHire(offers []string, rng *rand.Rand) string {
	best, bw := "", 0.0
	for _, o := range offers {
		if w := g.HireWeights[o]; w > bw {
			best, bw = o, w
		}
	}
	if best != "" {
		return best
	}
	var ok []string
	for _, o := range offers {
		if g.HireWeights[o] > -5 {
			ok = append(ok, o)
		}
	}
	if len(ok) == 0 {
		return ""
	}
	if len(ok) < len(offers) {
		return ok[rng.Intn(len(ok))]
	}
	return offers[rng.Intn(len(offers))]
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// String renders the genome as JSON.
func (g Genome) String() string {
	b, _ := json.Marshal(g)
	return string(b)
}
