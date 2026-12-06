package policy

import (
	"math"
	"math/rand"
	"sort"

	"tidebound/engine"
)

// Intents are what the diplomacy layer asks of the tactics. All fields are
// optional; the zero value means "play on your own".
type Intents struct {
	Allies  map[int]bool    `json:"allies,omitempty"`  // never attack these players' ports
	Targets map[int]float64 `json:"targets,omitempty"` // player -> preference (>1 preferred, <1 avoided)
	Stance  string          `json:"stance,omitempty"`  // style name; resolved to a genome by the caller
	Hold    int             `json:"hold,omitempty"`    // extra crew kept back (for promised gifts)
	// Relations is the diplomat's view of each other player, read by a Learner.
	Relations map[int]Relation `json:"relations,omitempty"`
}

// IntentAware is a bot that accepts intents and genome swaps.
type IntentAware interface {
	engine.Bot
	SetIntents(Intents)
	SetGenome(Genome)
	Genome() Genome
}

// Stats are behaviour measurements used by quality-diversity search.
type Stats struct {
	PlayerAttacks  int     `json:"player_attacks"`
	DormantAttacks int     `json:"dormant_attacks"`
	FirstRigH      float64 `json:"first_rig_h"` // -1 = never
	// specialists (learned tactics only)
	Attacks          int            `json:"attacks,omitempty"`            // attack launches
	AttacksWithSpecs int            `json:"attacks_with_specs,omitempty"` // of which carried a specialist
	SpecsLaunched    int            `json:"specs_launched,omitempty"`     // specialists sent anywhere
	Relocations      int            `json:"relocations,omitempty"`        // economy specialists moved to where they work
	Placements       int            `json:"placements,omitempty"`         // specialists moved between my ports by the place head
	PackageAttacks   int            `json:"package_attacks,omitempty"`    // attacks planned around a specialist package
	PackagesOffered  int            `json:"packages_offered,omitempty"`   // package attacks the attack head was offered
	ReserveOffered   int            `json:"reserve_offered,omitempty"`    // attacks offered that take crew from the reserve
	ReserveAttacks   int            `json:"reserve_attacks,omitempty"`    // of which launched
	EscortOffered    map[string]int `json:"escort_offered,omitempty"`     // go-or-stay decisions, by specialist kind
	EscortWent       map[string]int `json:"escort_went,omitempty"`        // of which it went
	Hires            map[string]int `json:"hires,omitempty"`              // hires by kind
}

// Candidate is one attack the policy considered this check-in.
type Candidate struct {
	Port     int       `json:"port"`
	Src      int       `json:"src"`
	Need     int       `json:"need"`
	Specs    []int     `json:"specs,omitempty"`   // a specialist package going with the crew
	Reserve  int       `json:"reserve,omitempty"` // crew taken from the source's reserve
	Score    float64   `json:"score"`             // heuristic, lower is better
	Features []float64 `json:"features"`
}

// NumFeatures is the length of a Chooser's candidate features (FeatureNames).
// The last candidate is always "launch nothing" (feature NumFeatures-1 set).
// Candidates carry AttackFeatureNames: these plus specialist features the
// learned attack head reads (zero for a Chooser).
const NumFeatures = 20

// AttackFeatureNames are the learned attack head's features: FeatureNames,
// then "pkg" (this attack carries a package of combat specialists from its
// source), "pkg_specs/3" (how many), "pkg_saved/50" (crew the package saves
// against attacking with crew alone), "def_specs/3" (specialists seen
// defending the target).
//
// Then "reserve/8": crew this attack takes from the reserve the policy
// otherwise keeps at its source (0 for ordinary attacks; such attacks are
// offered only when no source can make the attack without it), and
// "def_hidden": the target is another player's port whose specialists I
// can't see (no signalman), so "def_specs/3" says nothing about it.
var AttackFeatureNames = append(append([]string(nil), AttackFeatureNamesV2...), "reserve/8", "def_hidden")

// AttackFeatureNamesV2 are the attack features of tactics revisions 2 and 3
// (before reserve attacks and hidden defenders).
var AttackFeatureNamesV2 = append(append([]string(nil), FeatureNames...), "pkg", "pkg_specs/3", "pkg_saved/50", "def_specs/3")

// AttackFeatureNamesV1 are the attack features before specialist packages
// (tactics revisions 0 and 1).
var AttackFeatureNamesV1 = FeatureNames

// Indices of the attack features after FeatureNames.
const (
	fPkg = NumFeatures + iota
	fPkgSpecs
	fPkgSaved
	fDefSpecs
	fReserve
	fDefHidden
)

// Attack feature indices other packages read (diagnostics, evaluation).
const (
	FeatHint    = 11       // "heuristic": the hand-written choice
	FeatHour    = 18       // "hour/max_h"
	FeatNoop    = 19       // "noop": launch nothing
	FeatPackage = fPkg     // "pkg"
	FeatReserve = fReserve // "reserve/8"
)

// FeatureNames documents Candidate.Features, in order. Relation features
// (partner..betray) describe the target port's owner (0 for dormant ports).
var FeatureNames = []string{"bias", "need/50", "travel_h/24", "dormant", "rig", "reactor", "owner_is_leader",
	"owner_ore/victory", "my_ore/victory", "heuristic_rank/k", "spare_crew/50", "heuristic",
	"partner", "trust", "fear", "hostility", "betray", "owner_ports/my_ports", "hour/max_h", "noop"}

// Chooser picks one candidate index (the last one = no attack). When set,
// it replaces the heuristic "launch the best MaxTargets" step, so a learned
// model can re-rank the policy's own proposals.
type Chooser func(obs *engine.Observation, cands []Candidate) int

// Policy is the tunable tactical bot.
type Policy struct {
	G       Genome
	Intents Intents
	Stats   Stats
	Chooser Chooser
	// Learner, when set, makes the attack, rig and hire choices (and
	// replaces Chooser). Partners marked Betray become attackable.
	Learner Learner
	// Trace, when set, is told every attack decision's offered candidates
	// and choice, and every go-or-stay decision, for evaluation tools
	// (cmd/tidepuzzle). It never changes a choice; nil in play.
	Trace *Trace
	// NoReserve: never offer attacks that commit the reserve (the attack
	// options of tactics revisions before 4), for benchmarks.
	NoReserve bool
	// Rank, when set, re-ranks the learned attack head's attacks without
	// touching its hold decision (diagnostic benchmarks; nil in play).
	Rank *AttackRanker
	// Force, when set, forces one attack decision (continuation pilot; nil
	// in play).
	Force *AttackForce

	lastObs  *engine.Observation
	me       int
	rng      *rand.Rand
	cfg      *engine.Config
	rigSite  int
	tac      *tactical       // this check-in's specialist view (learned tactics only)
	placed   map[int]float64 // when the place head last considered each specialist
	state    []float64       // the situation summary for value estimates (CriticStateOf), for stateObs
	stateObs *engine.Observation
	picks    int // decisions recorded for stateObs so far
}

// New returns a policy playing genome g.
func New(g Genome) *Policy { return &Policy{G: g, rigSite: -1, Stats: Stats{FirstRigH: -1}} }

func (b *Policy) SetIntents(i Intents) { b.Intents = i }
func (b *Policy) SetGenome(g Genome)   { b.G = g }
func (b *Policy) Genome() Genome       { return b.G }

func (b *Policy) Setup(p int, rng *rand.Rand, cfg *engine.Config) {
	b.me, b.rng, b.cfg = p, rng, cfg
}
func (b *Policy) FirstCheckin() float64 { return 0 }
func (b *Policy) NextCheckin(float64) float64 {
	return math.Max(0.25, b.G.CheckinH+(b.rng.Float64()*2-1))
}
func (b *Policy) ChooseHire(offers []string) string {
	if b.Learner != nil {
		return b.learnHire(offers)
	}
	return b.G.ChooseHire(offers, b.rng)
}

func hasSpec(p engine.PortView, kind string) bool {
	for _, s := range p.Specs {
		if s.Kind == kind && !s.Captive {
			return true
		}
	}
	return false
}

// Act plays one check-in. The structure follows the greedy bot (defend,
// build rigs, expand), with every constant replaced by a genome knob and
// target choice shaped by intents.
func (b *Policy) Act(obs *engine.Observation, o *engine.Orders) {
	G := &b.G
	me := obs.Me
	b.lastObs = obs
	learn := b.Learner != nil
	reserve := int(G.Reserve) + b.Intents.Hold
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
	var tac *tactical // what the learned decisions know about specialists and threats
	if learn {
		tac = newTactical(obs, mine)
		b.tac = tac
	}
	byDist := func(to int) []int {
		out := append([]int(nil), ids...)
		sort.SliceStable(out, func(i, j int) bool { return obs.Dist(out[i], to) < obs.Dist(out[j], to) })
		return out
	}

	// 1) defend. Allies' ships are ignored only with probability TrustAllies.
	for _, s := range obs.Ships {
		if s.Owner == me || s.Gift {
			continue
		}
		if b.Intents.Allies[s.Owner] && b.rng.Float64() < G.TrustAllies {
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
			if src == p.ID || avail[src] <= reserve {
				continue
			}
			if s.ETA >= 0 && obs.TravelH(src, p.ID)+0.2 > s.ETA {
				continue
			}
			send := min(avail[src]-reserve, need)
			if learn {
				b.launch(o, tac, src, p.ID, send, launchReinforce, 0)
			} else {
				o.Launch(src, p.ID, send, nil, false)
			}
			avail[src] -= send
			need -= send
			if need <= 0 {
				break
			}
		}
		avail[p.ID] = 0
	}

	// 2) rigs
	if learn {
		b.learnRig(obs, o, mine, ids, avail, reserve, byDist)
	} else if float64(len(mine)) >= G.RigAt {
		b.buildRig(obs, o, mine, ids, avail, reserve, byDist)
	}

	// 3) expand / attack
	leader, leadOre := engine.None, -1.0
	for _, pl := range obs.Players {
		if pl.ID != me && pl.Alive && pl.Ore > leadOre {
			leader, leadOre = pl.ID, pl.Ore
		}
	}
	seesSpecs := signalled(obs)
	var targets []target
	for _, p := range obs.Ports {
		if p.Owner == me {
			continue
		}
		w := 1.0
		if p.Owner != engine.None {
			if !p.Visible {
				continue
			}
			if learn {
				// the network sees every visible player port; partners only when betraying
				if r, ok := b.Intents.Relations[p.Owner]; b.Intents.Allies[p.Owner] && !(ok && r.Betray) {
					continue
				}
			} else {
				if b.Intents.Allies[p.Owner] {
					continue
				}
				if tw, ok := b.Intents.Targets[p.Owner]; ok {
					w = tw
				}
				if w <= 0 || b.rng.Float64() > math.Min(1, G.Aggression*w) {
					continue
				}
			}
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
			need += int(G.Margin)
		}
		t := target{id: p.ID}
		if learn && p.Owner != engine.None {
			// learned tactics size attacks with the engine's own combat rules,
			// counting the specialists seen defending the port
			t.defCrew = p.Crew
			if p.Kind == engine.Shipyard {
				t.defCrew += int(6*(d/obs.ShipSpeed)/8) + 6
			}
			t.defCrew += inbound(obs, p, obs.TravelH(near, p.ID))
			t.sized, t.defKinds, t.shieldOn, t.shield = true, defenders(p), p.ShieldOn, p.Shield
			t.hidden = !seesSpecs
			need = engine.CrewToTake(nil, t.defCrew, t.defKinds, t.shieldOn, t.shield, maxCrewSearch) + int(G.Margin)
		}
		score := float64(need) * (d + G.DistBias)
		if p.Kind == engine.Rig {
			score *= G.RigTarget
		}
		if p.Owner != engine.None {
			score /= G.PlayerBias * w
			if p.Owner == leader {
				score /= G.LeaderFocus
			}
		}
		if G.Noise > 0 {
			score *= math.Exp(G.Noise * b.rng.NormFloat64())
		}
		t.score, t.need = score, need
		targets = append(targets, t)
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
	if learn || b.Chooser != nil {
		b.choose(obs, o, targets, committed, avail, reserve, byDist, leader)
		if learn {
			b.place(o, tac, ids, avail, reserve)
		}
		return
	}
	for i, t := range targets {
		if i >= int(G.MaxTargets) {
			break
		}
		if committed[t.id] {
			continue
		}
		for _, src := range byDist(t.id) {
			if avail[src]-reserve >= t.need {
				if o.Launch(src, t.id, t.need, nil, false) != 0 {
					if obs.Ports[t.id].Owner == engine.None {
						b.Stats.DormantAttacks++
					} else {
						b.Stats.PlayerAttacks++
					}
				}
				avail[src] -= t.need
				break
			}
		}
	}
}

type target struct {
	score float64
	id    int
	need  int
	// a player port, as the learned tactics see it (for specialist packages)
	sized    bool // crew need from the fight prediction
	defCrew  int
	defKinds []string
	shieldOn bool
	shield   float64
	hidden   bool // its specialists can't be seen
}

// inbound is the crew of visible ships reinforcing player port p (its
// owner's, or gifts) that arrive within h hours, before an attack sent now.
func inbound(obs *engine.Observation, p engine.PortView, h float64) int {
	n := 0
	for _, s := range obs.Ships {
		if s.TargetPort == p.ID && s.ETA >= 0 && s.ETA <= h && (s.Owner == p.Owner || s.Gift) {
			n += s.Crew
		}
	}
	return n
}

// signalled says whether I have a signalman, which shows the specialists at
// other players' visible ports (R-SPEC-SIGNALMAN). Without one they are hidden.
func signalled(obs *engine.Observation) bool {
	for _, p := range obs.Ports {
		if p.Owner != obs.Me {
			continue
		}
		for _, s := range p.Specs {
			if s.Owner == obs.Me && s.Kind == engine.SpSignalman {
				return true
			}
		}
	}
	for _, sh := range obs.Ships {
		if sh.Owner != obs.Me {
			continue
		}
		for _, s := range sh.Specs {
			if s.Owner == obs.Me && s.Kind == engine.SpSignalman {
				return true
			}
		}
	}
	return false
}

// maxReserveOptions bounds the attacks that commit the reserve offered
// per pick (after the ordinary options).
const maxReserveOptions = 3

// maxCrewSearch bounds the crew a fight prediction searches over.
const maxCrewSearch = 400

// defenders lists the specialist kinds seen defending a port.
func defenders(p engine.PortView) []string {
	var out []string
	for _, s := range p.Specs {
		if s.Owner == p.Owner && !s.Captive {
			out = append(out, s.Kind)
		}
	}
	return out
}

// choose repeatedly offers the Chooser up to MaxTargets feasible candidates
// plus "no attack", launching each pick, until it picks "no attack".
func (b *Policy) choose(obs *engine.Observation, o *engine.Orders, targets []target, committed map[int]bool,
	avail map[int]int, reserve int, byDist func(int) []int, leader int) {
	k := max(1, int(b.G.MaxTargets))
	myOre := 0.0
	for _, pl := range obs.Players {
		if pl.ID == obs.Me {
			myOre = pl.Ore
		}
	}
	vic := b.victory()
	myPorts := max(1, len(obs.Mine()))
	if b.Learner != nil {
		k = max(k, 6) // the network may launch more than the heuristic would
	}
	heurLeft := max(1, int(b.G.MaxTargets)) // picks the heuristic would still make
	nf := NumFeatures                       // a Chooser reads FeatureNames
	if b.Learner != nil {
		nf = len(AttackFeatureNames) // the learned attack head also reads specialist features
	}
	for picks := 0; picks < k; picks++ {
		var cands []Candidate
		crewCand := func(t target, src, fromReserve int) Candidate {
			p := obs.Ports[t.id]
			f := make([]float64, nf)
			f[0] = 1
			f[1] = float64(t.need) / 50
			f[2] = obs.TravelH(src, t.id) / 24
			f[3] = b2f(p.Owner == engine.None)
			f[4] = b2f(p.Kind == engine.Rig)
			f[5] = b2f(p.Kind == engine.Reactor)
			f[6] = b2f(p.Owner != engine.None && p.Owner == leader)
			if p.Owner != engine.None {
				f[7] = obs.Players[p.Owner].Ore / vic
				if r, ok := b.Intents.Relations[p.Owner]; ok {
					f[12], f[13], f[14], f[15], f[16] = b2f(r.Partner), r.Trust, r.Fear, r.Hostility, b2f(r.Betray)
				}
				f[17] = math.Min(3, float64(obs.Players[p.Owner].Ports)/float64(myPorts))
			}
			f[8] = myOre / vic
			f[9] = float64(len(cands)) / float64(k)
			f[10] = float64(avail[src]-reserve-t.need) / 50
			f[11] = b2f(len(cands) == 0 && heurLeft > 0 && fromReserve == 0)
			f[18] = obs.T / b.maxH()
			if b.Learner != nil {
				f[fReserve] = float64(fromReserve) / 8
				f[fDefHidden] = b2f(t.hidden)
			}
			return Candidate{Port: t.id, Src: src, Need: t.need, Score: t.score, Features: f, Reserve: fromReserve}
		}
		for _, t := range targets {
			if len(cands) >= k {
				break
			}
			if committed[t.id] {
				continue
			}
			for _, src := range byDist(t.id) {
				if avail[src]-reserve >= t.need {
					cands = append(cands, crewCand(t, src, 0))
					break
				}
			}
		}
		if b.Learner != nil && b.tac != nil {
			b.packages(obs, targets, committed, avail, reserve, &cands, heurLeft > 0, false)
		}
		if b.Learner != nil && !b.NoReserve {
			// then, as extra options, attacks no source can make while
			// keeping its reserve, from the nearest source that can by
			// committing some of it (never crew held back for promised
			// gifts): specialist packages first, then crew alone
			n := len(cands)
			if b.tac != nil {
				b.packages(obs, targets, committed, avail, reserve, &cands, false, true)
			}
			offered := map[int]bool{}
			for _, c := range cands {
				offered[c.Port] = true
			}
			for _, t := range targets {
				if len(cands)-n >= maxReserveOptions {
					break
				}
				if committed[t.id] || offered[t.id] {
					continue
				}
				for _, src := range byDist(t.id) {
					if avail[src]-b.Intents.Hold >= t.need {
						cands = append(cands, crewCand(t, src, t.need-(avail[src]-reserve)))
						break
					}
				}
			}
			b.Stats.ReserveOffered += len(cands) - n
		}
		noop := make([]float64, nf)
		noop[0], noop[NumFeatures-1] = 1, 1
		ordinary := 0 // options that keep the reserve
		for _, c := range cands {
			if c.Reserve == 0 {
				ordinary++
			}
		}
		noop[11] = b2f(ordinary == 0 || heurLeft <= 0) // as before reserve options existed
		noop[8], noop[18] = myOre/vic, obs.T/b.maxH()
		cands = append(cands, Candidate{Port: -1, Src: -1, Features: noop})
		if len(cands) == 1 {
			return // nothing feasible: no decision to make
		}
		var i int
		if b.Learner != nil {
			fs := make([][]float64, len(cands))
			for j, c := range cands {
				fs[j] = c.Features
			}
			i = b.pick(HeadAttack, fs)
			if b.Rank != nil {
				i = b.Rank.Rerank(fs, i, picks)
			}
			if b.Force != nil {
				i = b.Force.decide(fs, i, picks, obs.T)
			}
		} else {
			i = b.Chooser(obs, cands)
		}
		heurLeft--
		if b.Trace != nil && b.Trace.Attack != nil {
			b.Trace.Attack(cands, i, picks)
		}
		if i < 0 || i >= len(cands)-1 {
			return
		}
		c := cands[i]
		committed[c.Port] = true
		avail[c.Src] -= c.Need
		var id int
		if b.Learner != nil && b.tac != nil {
			kind, margin := launchAttackDormant, 0
			if p := obs.Ports[c.Port]; p.Owner != engine.None {
				kind, margin = launchAttackPlayer, c.Need-(p.Crew+int(p.Shield))
			}
			id = b.launchWith(o, b.tac, c.Src, c.Port, c.Need, kind, margin, c.Specs)
			if id != 0 && len(c.Specs) > 0 {
				b.Stats.PackageAttacks++
			}
			if id != 0 && c.Reserve > 0 {
				b.Stats.ReserveAttacks++
			}
		} else {
			id = o.Launch(c.Src, c.Port, c.Need, nil, false)
		}
		if b.Force != nil {
			b.Force.launched(id != 0)
		}
		if id != 0 {
			if obs.Ports[c.Port].Owner == engine.None {
				b.Stats.DormantAttacks++
			} else {
				b.Stats.PlayerAttacks++
			}
		}
	}
}

func b2f(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

// LinearChooser scores candidates with weights·features and takes the best
// (a trained re-ranker from python/train_reinforce.py).
func LinearChooser(w []float64) Chooser {
	return func(_ *engine.Observation, cands []Candidate) int {
		best, bv := len(cands)-1, -1e300
		for i, c := range cands {
			v := 0.0
			for j, x := range c.Features {
				if j < len(w) {
					v += w[j] * x
				}
			}
			if v > bv {
				best, bv = i, v
			}
		}
		return best
	}
}

func (b *Policy) buildRig(obs *engine.Observation, o *engine.Orders, mine map[int]engine.PortView, ids []int,
	avail map[int]int, reserve int, byDist func(int) []int) {
	prefer := b.preferRigKind(mine)
	var cands []int
	for _, id := range ids {
		p := mine[id]
		if p.Kind != engine.Rig && !hasSpec(p, engine.SpCommodore) && avail[id] >= obs.RigCost+reserve {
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
			if b.Stats.FirstRigH < 0 {
				b.Stats.FirstRigH = obs.T
			}
		}
		return
	}
	site := b.rigSiteFor(mine, ids, avail)
	b.rigSite = site
	if site == -1 {
		return
	}
	b.stockpile(obs, o, site, avail, reserve, byDist)
}
