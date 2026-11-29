package policy

import (
	"math"
	"sort"

	"tidebound/engine"
)

// Relation is the diplomat's current view of one other player, which the
// tactics read as features. The LLM updates it from conversation.
type Relation struct {
	Partner   bool    `json:"partner"`   // an active pact (set by the agent from the game)
	Trust     float64 `json:"trust"`     // 0..1: will they keep their word
	Fear      float64 `json:"fear"`      // 0..1: how likely they attack or betray me soon
	Hostility float64 `json:"hostility"` // 0..1: how much I want them hurt
	Betray    bool    `json:"betray"`    // a partner I am willing to attack (breaks the pact)
}

// Head names one kind of decision a Learner makes.
type Head int

const (
	HeadAttack Head = iota // which port to send crew at next, or stop
	HeadRig                // build a rig now, save crew for one, or neither
	HeadHire               // which offered specialist to hire, or none
	NumHeads
)

var HeadNames = []string{"attack", "rig", "hire"}

// Learner makes the policy's choices when set: given one feature vector per
// option it returns the option's index. Defence stays heuristic.
type Learner interface {
	Pick(h Head, options [][]float64) int
}

// Feature names per head. Every head has a "heuristic" feature that marks the
// option the hand-written policy would take, so a fresh network can start by
// imitating it.
var (
	RigFeatureNames = []string{"bias", "build", "save", "noop", "heuristic", "shipyard", "reactor",
		"avail/100", "rig_cost/100", "rigs/5", "my_ports/20", "my_ore/victory", "hour/max_h", "threat/50", "cap_slack/100"}
	hireFixed        = []string{"bias", "none", "heuristic", "my_ports/20", "hour/max_h"}
	HireFeatureNames = append(append([]string(nil), hireFixed...), engine.Hireable()...)
)

// FeatureCount is the length of a head's feature vectors.
func FeatureCount(h Head) int {
	switch h {
	case HeadAttack:
		return NumFeatures
	case HeadRig:
		return len(RigFeatureNames)
	}
	return len(HireFeatureNames)
}

// FeatureNamesOf returns a head's feature names.
func FeatureNamesOf(h Head) []string {
	switch h {
	case HeadAttack:
		return FeatureNames
	case HeadRig:
		return RigFeatureNames
	}
	return HireFeatureNames
}

func (b *Policy) maxH() float64 {
	if b.cfg != nil && b.cfg.MaxHours > 0 {
		return b.cfg.MaxHours
	}
	return 300
}

func (b *Policy) victory() float64 {
	if b.cfg != nil && b.cfg.VictoryOre > 0 {
		return b.cfg.VictoryOre
	}
	return 200
}

func myOre(obs *engine.Observation) float64 {
	for _, pl := range obs.Players {
		if pl.ID == obs.Me {
			return pl.Ore
		}
	}
	return 0
}

// learnRig lets the Learner decide about rigs: build at one of the feasible
// sites, keep saving crew toward the heuristic's site, or do nothing.
func (b *Policy) learnRig(obs *engine.Observation, o *engine.Orders, mine map[int]engine.PortView, ids []int,
	avail map[int]int, reserve int, byDist func(int) []int) {
	rigs := 0
	for _, p := range mine {
		if p.Kind == engine.Rig {
			rigs++
		}
	}
	threat := map[int]int{}
	for _, s := range obs.Ships {
		if s.Owner != obs.Me && !s.Gift {
			threat[s.TargetPort] += s.Crew
		}
	}
	heurOn := float64(len(mine)) >= b.G.RigAt
	var sites []int
	for _, id := range ids {
		p := mine[id]
		if p.Kind != engine.Rig && !hasSpec(p, engine.SpCommodore) && avail[id] >= obs.RigCost+reserve {
			sites = append(sites, id)
		}
	}
	sort.SliceStable(sites, func(i, j int) bool { return avail[sites[i]] > avail[sites[j]] })
	if len(sites) > 4 {
		sites = sites[:4]
	}
	saveSite := b.rigSiteFor(mine, ids, avail)
	base := func() []float64 {
		f := make([]float64, len(RigFeatureNames))
		f[0] = 1
		f[9] = float64(rigs) / 5
		f[10] = float64(len(mine)) / 20
		f[11] = myOre(obs) / b.victory()
		f[12] = obs.T / b.maxH()
		f[14] = float64(obs.Cap-obs.TotalCrew) / 100
		f[8] = float64(obs.RigCost) / 100
		return f
	}
	var opts [][]float64
	heurPick := 2 // noop
	if heurOn && len(sites) > 0 {
		heurPick = 0
	} else if heurOn && saveSite >= 0 {
		heurPick = 1
	}
	for i, id := range sites {
		f := base()
		p := mine[id]
		f[1], f[5], f[6] = 1, b2f(p.Kind == engine.Shipyard), b2f(p.Kind == engine.Reactor)
		f[7], f[13] = float64(avail[id])/100, float64(threat[id])/50
		f[4] = b2f(heurPick == 0 && i == 0)
		opts = append(opts, f)
	}
	saveIdx := -1
	if saveSite >= 0 {
		f := base()
		p := mine[saveSite]
		f[2], f[5], f[6] = 1, b2f(p.Kind == engine.Shipyard), b2f(p.Kind == engine.Reactor)
		f[7], f[13] = float64(avail[saveSite])/100, float64(threat[saveSite])/50
		f[4] = b2f(heurPick == 1)
		saveIdx = len(opts)
		opts = append(opts, f)
	}
	noop := base()
	noop[3], noop[4] = 1, b2f(heurPick == 2)
	opts = append(opts, noop)
	i := b.Learner.Pick(HeadRig, opts)
	switch {
	case i >= 0 && i < len(sites):
		if o.BuildRig(sites[i]) {
			avail[sites[i]] -= obs.RigCost
			b.rigSite = -1
			if b.Stats.FirstRigH < 0 {
				b.Stats.FirstRigH = obs.T
			}
		}
	case i == saveIdx:
		b.rigSite = saveSite
		b.stockpile(obs, o, saveSite, avail, reserve, byDist)
	}
}

// learnHire lets the Learner pick among hire offers (or none).
func (b *Policy) learnHire(offers []string) string {
	heur := b.G.ChooseHire(offers, b.rng)
	kinds := engine.Hireable()
	idx := map[string]int{}
	for i, k := range kinds {
		idx[k] = len(hireFixed) + i
	}
	ports, t := 0.0, 0.0
	if b.lastObs != nil {
		ports, t = float64(len(b.lastObs.Mine()))/20, b.lastObs.T/b.maxH()
	}
	var opts [][]float64
	for _, o := range offers {
		f := make([]float64, len(HireFeatureNames))
		f[0], f[2], f[3], f[4] = 1, b2f(o == heur), ports, t
		if j, ok := idx[o]; ok {
			f[j] = 1
		}
		opts = append(opts, f)
	}
	none := make([]float64, len(HireFeatureNames))
	none[0], none[1], none[2], none[3], none[4] = 1, 1, b2f(heur == ""), ports, t
	opts = append(opts, none)
	i := b.Learner.Pick(HeadHire, opts)
	if i < 0 || i >= len(offers) {
		return ""
	}
	return offers[i]
}

// rigSiteFor is the port the heuristic saves crew at for its next rig.
func (b *Policy) rigSiteFor(mine map[int]engine.PortView, ids []int, avail map[int]int) int {
	if p, ok := mine[b.rigSite]; ok && p.Kind != engine.Rig {
		return b.rigSite
	}
	prefer := b.preferRigKind(mine)
	site, best := -1, -1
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
	return site
}

func (b *Policy) preferRigKind(mine map[int]engine.PortView) engine.Kind {
	reactors, yards := 0, 0
	for _, p := range mine {
		switch p.Kind {
		case engine.Reactor:
			reactors++
		case engine.Shipyard:
			yards++
		}
	}
	if b.lastObs != nil && (b.lastObs.Cap-b.lastObs.TotalCrew > 60 || yards <= 2) && reactors > 1 {
		return engine.Reactor
	}
	return engine.Shipyard
}

// stockpile sends spare crew toward site until it can afford a rig.
func (b *Policy) stockpile(obs *engine.Observation, o *engine.Orders, site int, avail map[int]int, reserve int,
	byDist func(int) []int) {
	need := obs.RigCost + reserve - avail[site]
	for _, src := range byDist(site) {
		if need <= 0 {
			break
		}
		spare := avail[src] - 2*reserve
		if src == site || spare <= 0 {
			continue
		}
		send := min(spare, need)
		o.Launch(src, site, send, nil, false)
		avail[src] -= send
		need -= send
	}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }
