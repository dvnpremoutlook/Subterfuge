package puzzle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"tidebound/arena"
	"tidebound/engine"
)

// GeneratorVersion is recorded with every puzzle.
const GeneratorVersion = "tidepuzzle/1"

// Edit is one change to a rebuilt position (enhanced and extreme puzzles).
type Edit struct {
	Op     string  `json:"op"` // add_spec, remove_spec, set_crew, set_shield, set_owner
	Port   int     `json:"port"`
	Owner  int     `json:"owner,omitempty"`
	Kind   string  `json:"kind,omitempty"`
	SpecID int     `json:"spec_id,omitempty"`
	Crew   int     `json:"crew,omitempty"`
	Shield float64 `json:"shield,omitempty"`
	On     bool    `json:"on,omitempty"`
}

// ApplyEdits applies edits in order.
func ApplyEdits(g *engine.Game, edits []Edit) error {
	for _, e := range edits {
		var err error
		switch e.Op {
		case "add_spec":
			_, err = g.AddSpecialist(e.Port, e.Kind, e.Owner)
		case "remove_spec":
			err = g.RemoveSpecialist(e.SpecID)
		case "set_crew":
			o := g.Ports[e.Port]
			err = g.EditPort(e.Port, o.Owner, e.Crew, o.Shield, o.ShieldOn)
		case "set_shield":
			err = g.SetPortShield(e.Port, e.Shield, e.On)
		case "set_owner":
			o := g.Ports[e.Port]
			err = g.EditPort(e.Port, e.Owner, o.Crew, o.Shield, o.ShieldOn)
		default:
			err = fmt.Errorf("unknown edit %q", e.Op)
		}
		if err != nil {
			return fmt.Errorf("edit %+v: %w", e, err)
		}
	}
	return nil
}

// Plausible checks an edited position against its unedited parent: the
// edits may not make it less like a reachable game. Each player's free
// specialists (besides the Commodore; captives don't count) may not exceed
// both the parent's count and the hire offers it has had; total crew may
// not exceed both the parent's and 120% of its cap; an edited port's shield
// may not exceed its maximum. Passing does not prove the position reachable
// (reachability "plausible_only").
func Plausible(parent, g *engine.Game, edits []Edit) []string {
	var bad []string
	free := func(gm *engine.Game, p int) (int, int, int) {
		ob := gm.Observe(p)
		n := 0
		for _, port := range ob.Ports {
			if port.Owner != p {
				continue
			}
			for _, s := range port.Specs {
				if s.Owner == p && !s.Captive && s.Kind != engine.SpCommodore {
					n++
				}
			}
		}
		return n, ob.TotalCrew, ob.Cap
	}
	for p := range g.Players {
		n0, c0, _ := free(parent, p)
		n1, c1, cap1 := free(g, p)
		if n1 > max(n0, g.OffersMade(p)) {
			bad = append(bad, fmt.Sprintf("player %d has %d free specialists after %d hire offers", p, n1, g.OffersMade(p)))
		}
		if c1 > max(c0, cap1+cap1/5) {
			bad = append(bad, fmt.Sprintf("player %d has %d crew, cap %d", p, c1, cap1))
		}
	}
	for _, e := range edits {
		if e.Op == "set_shield" {
			o := g.Ports[e.Port]
			if o.Shield > g.MaxShield(o)+1e-9 {
				bad = append(bad, fmt.Sprintf("port %d shield %.0f over its maximum %.0f", o.ID, o.Shield, g.MaxShield(o)))
			}
		}
	}
	return bad
}

// Fixture builds a constructed position: a fresh game (every seat idle) in
// which the actor's home port gets SrcCrew crew and SrcKinds specialists,
// and the nearest unowned reactor (no crew production) becomes player 1's with DefCrew crew,
// the shield given and DefKinds specialists. With Signalman the actor also
// gets a signalman at home, so it can see the defenders' specialists.
type Fixture struct {
	Name      string   `json:"name"`
	Seed      int64    `json:"seed"`
	Players   int      `json:"players"`
	SrcCrew   int      `json:"src_crew"`
	SrcKinds  []string `json:"src_kinds"`
	DefCrew   int      `json:"def_crew"`
	DefShield float64  `json:"def_shield"`
	DefKinds  []string `json:"def_kinds"`
	Signalman bool     `json:"signalman"`
	// Second, if set, adds a second target for split-force fixtures.
	Second *Fixture `json:"second,omitempty"`
}

// Build makes the fixture's game; it returns the game and (source, targets).
func (f Fixture) Build() (*engine.Game, [2]int, error) {
	n := max(2, f.Players)
	bots := make([]engine.Bot, n)
	names := make([]string, n)
	for i := range bots {
		bots[i] = idle{}
		names[i] = fmt.Sprintf("agent-%d", i+1)
	}
	g := engine.New(bots, f.Seed, nil, names)
	src := -1
	for _, o := range g.Ports {
		if o.Owner == 0 {
			src = o.ID
			break
		}
	}
	if src < 0 {
		return nil, [2]int{}, fmt.Errorf("no home port")
	}
	targets := [2]int{-1, -1}
	pick := func(skip int) int {
		best, bd := -1, 0.0
		for _, o := range g.Ports {
			if o.Owner != engine.None || o.Kind != engine.Reactor || o.ID == skip {
				continue
			}
			if d := g.PortDist(src, o.ID); best < 0 || d < bd {
				best, bd = o.ID, d
			}
		}
		return best
	}
	set := func(t int, fx Fixture) error {
		if err := g.EditPort(t, 1, fx.DefCrew, 0, fx.DefShield > 0); err != nil {
			return err
		}
		if err := g.SetPortShield(t, fx.DefShield, fx.DefShield > 0); err != nil {
			return err
		}
		for _, k := range fx.DefKinds {
			if _, err := g.AddSpecialist(t, k, 1); err != nil {
				return err
			}
		}
		return nil
	}
	targets[0] = pick(-1)
	if targets[0] < 0 {
		return nil, targets, fmt.Errorf("no unowned reactor")
	}
	if err := set(targets[0], f); err != nil {
		return nil, targets, err
	}
	if f.Second != nil {
		targets[1] = pick(targets[0])
		if targets[1] < 0 {
			return nil, targets, fmt.Errorf("no second reactor")
		}
		if err := set(targets[1], *f.Second); err != nil {
			return nil, targets, err
		}
	}
	o := g.Ports[src]
	if err := g.EditPort(src, 0, f.SrcCrew, o.Shield, o.ShieldOn); err != nil {
		return nil, targets, err
	}
	for _, k := range f.SrcKinds {
		if _, err := g.AddSpecialist(src, k, 0); err != nil {
			return nil, targets, err
		}
	}
	if f.Signalman {
		if _, err := g.AddSpecialist(src, engine.SpSignalman, 0); err != nil {
			return nil, targets, err
		}
	}
	return g, targets, nil
}

// --- certification -------------------------------------------------------

// Options bound generation and certification.
type Options struct {
	Budget  int     // predictor calls per fight (default DefaultBudget)
	Horizon float64 // continuation hours beyond the travel time (default 12)
	Seed    int64
}

func (o Options) defaults() Options {
	if o.Budget <= 0 {
		o.Budget = DefaultBudget
	}
	if o.Horizon <= 0 {
		o.Horizon = 12
	}
	return o
}

// Certify fills a puzzle's Answer from its rebuilt position: the oracle per
// target in both information modes, counterfactuals, the knife-edge label,
// a joint search for several targets, and an engine continuation of each
// shortlisted plan. It also fills the input's hashes and difficulty data.
func Certify(p *Puzzle, opt Options) error {
	opt = opt.defaults()
	g, err := p.Rebuild()
	if err != nil {
		return err
	}
	in := &p.Input
	in.StateHash = g.StateHash()
	in.ObsHash = obsHash(g, in.Actor)
	a := &Answer{CertSeed: opt.Seed}
	kinds := map[string]bool{}
	in.FriendlySpecs, in.EnemySpecs = 0, 0
	for ti, t := range in.Objective.Targets {
		src := in.Objective.Sources[min(ti, len(in.Objective.Sources)-1)]
		f, err := FightAt(g, in.Actor, src, t, Visible)
		if err != nil {
			return err
		}
		full, err := FightAt(g, in.Actor, src, t, Full)
		if err != nil {
			return err
		}
		if ti == 0 || src != in.Objective.Sources[0] {
			in.FriendlySpecs += len(f.Kinds)
			for _, k := range f.Kinds {
				kinds[k] = true
			}
		}
		in.EnemySpecs += len(f.DefKinds)
		for _, k := range f.DefKinds {
			kinds["def:"+k] = true
		}
		c := Solve(f, opt.Budget)
		a.Fights, a.Certs = append(a.Fights, f), append(a.Certs, c)
		a.FullCert = append(a.FullCert, Solve(full, opt.Budget))
		cf := Counterfactuals(f, c, opt.Budget)
		a.Counterfactuals = append(a.Counterfactuals, cf)
		if c.Feasible { // "essential" only means something when the fight can be won
			a.Essential = append(a.Essential, Essential(cf))
		} else {
			a.Essential = append(a.Essential, nil)
		}
		if KnifeEdge(f, c) {
			a.KnifeEdge = true
		}
	}
	in.DistinctKinds, in.Kinds = len(kinds), nil
	for k := range kinds {
		in.Kinds = append(in.Kinds, k)
	}
	sort.Strings(in.Kinds)
	in.Orders = len(in.Objective.Targets)
	horizon := opt.Horizon
	for ti, t := range in.Objective.Targets {
		src := in.Objective.Sources[min(ti, len(in.Objective.Sources)-1)]
		horizon = maxf(horizon, travelH(g, src, t)+opt.Horizon)
	}
	in.Objective.Horizon = horizon
	// every candidate plan is played forward in the engine; only those
	// that capture every target are accepted
	check := func(ls []Launch, tags []string) {
		ap := AcceptedPlan{Launches: ls, Tags: tags, Engine: Verify(g, in.Actor, ls, opt.Seed+1, horizon)}
		ok := ap.Engine.Accepted
		for _, c := range ap.Engine.Captured {
			ok = ok && c
		}
		if ok {
			a.Accepted = append(a.Accepted, ap)
		} else {
			a.StaticOnly = append(a.StaticOnly, ap)
		}
	}
	if len(in.Objective.Targets) == 1 {
		for _, pl := range a.Certs[0].Shortlist {
			check([]Launch{{Src: a.Fights[0].Source, Target: a.Fights[0].Target, Crew: pl.Crew, SpecIDs: pl.SpecIDs}}, pl.Tags)
		}
		// all-in: every eligible specialist and all the crew. Tried when
		// nothing else captured (for a restraint puzzle it must fail too).
		if len(a.Accepted) == 0 && a.Fights[0].Avail > 0 {
			check([]Launch{{Src: a.Fights[0].Source, Target: a.Fights[0].Target, Crew: a.Fights[0].Avail, SpecIDs: a.Fights[0].SpecIDs}},
				[]string{"all_in"})
		}
	} else {
		j := SolveJoint(a.Fights, a.Certs)
		a.Joint = &j
		for _, pl := range j.Shortlist {
			check(pl.Launches, pl.Tags)
		}
	}
	a.Feasible = len(a.Accepted) > 0
	if in.Objective.Type == "restraint" && a.Feasible {
		return fmt.Errorf("%s: restraint puzzle, but a launch captures in the engine", p.ID)
	}
	p.Answer = a
	p.seal()
	return nil
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// obsHash fingerprints the actor's observation (what the policy sees).
func obsHash(g *engine.Game, actor int) string {
	b, _ := json.Marshal(g.Observe(actor))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

func idleBots(n int) []engine.Bot {
	out := make([]engine.Bot, n)
	for i := range out {
		out[i] = idle{}
	}
	return out
}

// --- natural ---------------------------------------------------------------

// Mine finds puzzles in recorded games: every EveryH hours, for every
// agent, each of its ports holding at least MinSpecs eligible (combat or
// attacking) specialists, against each visible enemy port within MaxTravelH.
// Kept when interesting:
//   - layered-assault: crew alone can't take it, some package can;
//   - resource-efficient: crew alone can, a package saves ≥ 5 crew;
//   - restraint: nothing the actor has can take it, though crew alone would
//     need at most twice what it has (a tempting target);
//   - hidden-counter: the visible and full-state answers differ.
//
// At most PerGame puzzles per game and family.
type MineOptions struct {
	EveryH     float64
	MinSpecs   int
	MaxTravelH float64
	PerGame    int
	Options
}

func (m MineOptions) defaults() MineOptions {
	if m.EveryH <= 0 {
		m.EveryH = 12
	}
	if m.MinSpecs <= 0 {
		m.MinSpecs = 2
	}
	if m.MaxTravelH <= 0 {
		m.MaxTravelH = 24
	}
	if m.PerGame <= 0 {
		m.PerGame = 3
	}
	m.Options = m.Options.defaults()
	return m
}

// Mine generates natural puzzles from records.
func Mine(recs []arena.GameRecord, mo MineOptions) []Puzzle {
	mo = mo.defaults()
	var out []Puzzle
	for gi, r := range recs {
		perFamily := map[string]int{}
		for t := 24.0; t < r.Hours-12; t += mo.EveryH {
			g := r.Rebuild(t)
			if g.Result != nil {
				break
			}
			for actor, pl := range g.Players {
				if !pl.Alive || !arena.IsAgent(pl.Name) {
					continue
				}
				ob := g.Observe(actor)
				for _, sp := range ob.Mine() {
					n := 0
					for _, s := range sp.Specs {
						if s.Owner == actor && !s.Captive && fighter(s.Kind) {
							n++
						}
					}
					if n < mo.MinSpecs {
						continue
					}
					for _, tp := range ob.Ports {
						if tp.Owner == engine.None || tp.Owner == actor || !tp.Visible || travelH(g, sp.ID, tp.ID) > mo.MaxTravelH ||
							partners(ob, actor, tp.Owner) {
							continue // (attacking a pact partner is a diplomacy question, not this puzzle's)
						}
						f, err := FightAt(g, actor, sp.ID, tp.ID, Visible)
						if err != nil {
							continue
						}
						c := Solve(f, mo.Budget)
						full, _ := FightAt(g, actor, sp.ID, tp.ID, Full)
						fc := Solve(full, mo.Budget)
						fam := family(f, c, fc)
						if fam == "" || perFamily[fam] >= mo.PerGame {
							continue
						}
						perFamily[fam]++
						typ := "capture"
						if fam == "restraint" {
							typ = "restraint"
						}
						p := Puzzle{Schema: SchemaVersion, Collection: "natural", Family: fam,
							Lineage:   fmt.Sprintf("game-%d", r.Seed),
							Generator: fmt.Sprintf("%s mine seed %d", GeneratorVersion, mo.Seed),
							Input: Input{Position: Position{Record: &recs[gi], Hour: t}, Actor: actor, ActorName: pl.Name,
								Objective:    Objective{Type: typ, Sources: []int{sp.ID}, Targets: []int{tp.ID}},
								Reachability: "replay_verified"}}
						p.ID = fmt.Sprintf("nat-%d-%04.0f-%d-%d-%d", r.Seed, t, actor, sp.ID, tp.ID)
						out = append(out, p)
					}
				}
			}
		}
	}
	return out
}

// family classifies a fight; "" = not interesting.
func family(f Fight, c, full Certificate) string {
	if c.Feasible != full.Feasible || c.Feasible && c.MinCrew != full.MinCrew {
		return "hidden-counter"
	}
	switch {
	case c.Feasible && c.CrewOnly == 0:
		return "layered-assault"
	case c.Feasible && c.CrewOnly > 0 && c.CrewOnly-c.MinCrew >= 5:
		return "resource-efficient"
	case !c.Feasible:
		only := engine.CrewToTake(nil, f.DefCrew, f.DefKinds, f.ShieldOn, f.Shield, 1000)
		if only <= 2*max(1, f.Avail) {
			return "restraint"
		}
	}
	return ""
}

// --- enhanced --------------------------------------------------------------

var fighterKinds = []string{engine.SpGunner, engine.SpBosun, engine.SpFireship, engine.SpMarine, engine.SpBoardingMstr,
	engine.SpBreacher, engine.SpAgitator}

// Enhance makes Variants edited copies of each natural puzzle: extra combat
// specialists at the source, defending specialists or crew at the target.
// Each must pass Plausible (reachability plausible_only); one that fails
// becomes an extreme (stress_only) puzzle. Variants keep their parent's
// lineage, so they share its split.
func Enhance(nat []Puzzle, variants int, opt Options) []Puzzle {
	opt = opt.defaults()
	rng := rand.New(rand.NewSource(opt.Seed + 7))
	var out []Puzzle
	for _, p := range nat {
		if len(p.Input.Objective.Targets) != 1 {
			continue
		}
		src, dst := p.Input.Objective.Sources[0], p.Input.Objective.Targets[0]
		g0, err := p.Rebuild()
		if err != nil {
			continue
		}
		defOwner := g0.Ports[dst].Owner
		for v := 0; v < variants; v++ {
			var edits []Edit
			fam := ""
			switch rng.Intn(3) {
			case 0: // more of our specialists: a richer combination. Within the
				// hire bound a fighter is added; beyond it, one of the actor's
				// own non-combat specialists is swapped for it (it could have
				// hired the fighter instead)
				slack := g0.OffersMade(p.Input.Actor) - freeSpecs(g0, p.Input.Actor)
				swaps := swappable(g0, p.Input.Actor)
				for i := 0; i < 1+rng.Intn(3); i++ {
					k := fighterKinds[rng.Intn(len(fighterKinds))]
					if slack <= 0 && len(swaps) > 0 {
						edits = append(edits, Edit{Op: "remove_spec", SpecID: swaps[0]})
						swaps = swaps[1:]
					} else {
						slack--
					}
					edits = append(edits, Edit{Op: "add_spec", Port: src, Owner: p.Input.Actor, Kind: k})
				}
				fam = "layered-assault"
			case 1: // a counter at the target
				k := []string{engine.SpMarine, engine.SpGunner, engine.SpFireship}[rng.Intn(3)]
				edits = append(edits, Edit{Op: "add_spec", Port: dst, Owner: defOwner, Kind: k})
				fam = "counter"
			default: // a stronger target
				o := g0.Ports[dst]
				edits = append(edits, Edit{Op: "set_crew", Port: dst, Crew: o.Crew + 5 + rng.Intn(max(1, o.Crew/3+1))})
				fam = "layered-assault"
			}
			q := p
			q.Input.Position.Edits = append(append([]Edit(nil), p.Input.Position.Edits...), edits...)
			q.Collection, q.Input.Reachability = "enhanced", "plausible_only"
			q.ID = fmt.Sprintf("%s-e%d", strings.Replace(p.ID, "nat-", "enh-", 1), v)
			q.Generator = fmt.Sprintf("%s enhance seed %d", GeneratorVersion, opt.Seed)
			g, err := q.Rebuild()
			if err != nil {
				continue
			}
			if bad := Plausible(g0, g, edits); len(bad) > 0 {
				q.Collection, q.Input.Reachability = "extreme", "stress_only"
				q.Input.Objective.Note = "edited beyond plausibility: " + strings.Join(bad, "; ")
			}
			f, err := FightAt(g, q.Input.Actor, src, dst, Visible)
			if err != nil {
				continue
			}
			full, _ := FightAt(g, q.Input.Actor, src, dst, Full)
			c, fc := Solve(f, opt.Budget), Solve(full, opt.Budget)
			if got := family(f, c, fc); got != "" {
				fam = got
			} else {
				continue // nothing to decide after the edit
			}
			q.Family = fam
			q.Input.Objective.Type = "capture"
			if fam == "restraint" {
				q.Input.Objective.Type = "restraint"
			}
			out = append(out, q)
		}
	}
	return out
}

// --- extreme and regression ------------------------------------------------

// Regression is the fixed set of engine-agreement fixtures: the three
// specialist-puzzle examples (six, seven and five essential specialists),
// plus restraint, counter, stacking and tie cases.
func Regression() []Puzzle {
	G, B, A, Br, M, F := engine.SpGunner, engine.SpBosun, engine.SpAgitator, engine.SpBreacher, engine.SpMarine, engine.SpFireship
	fx := []struct {
		fam string
		typ string
		f   Fixture
	}{
		{"layered-assault", "capture", Fixture{Name: "A-six-essential", SrcCrew: 40, SrcKinds: []string{G, G, B, A, Br, M}, DefCrew: 60, DefShield: 24, DefKinds: []string{G, G}}},
		{"layered-assault", "capture", Fixture{Name: "B-seven-essential", SrcCrew: 40, SrcKinds: []string{G, G, B, B, A, Br, M}, DefCrew: 70, DefShield: 32, DefKinds: []string{G, G}}},
		{"layered-assault", "capture", Fixture{Name: "C-five-essential-fireship", SrcCrew: 32, SrcKinds: []string{F, G, B, Br, M}, DefCrew: 66, DefShield: 20, DefKinds: []string{G, G}}},
		{"restraint", "restraint", Fixture{Name: "restraint-too-strong", SrcCrew: 30, SrcKinds: []string{G, B}, DefCrew: 80, DefShield: 20, DefKinds: []string{M}}},
		{"counter", "capture", Fixture{Name: "counter-marine-blocks-gunners", SrcCrew: 40, SrcKinds: []string{G, G, G, B}, DefCrew: 45, DefShield: 0, DefKinds: []string{M}}},
		{"stacking", "capture", Fixture{Name: "stacking-three-gunners", SrcCrew: 12, SrcKinds: []string{G, G, G}, DefCrew: 35, DefShield: 0}},
		{"tie", "capture", Fixture{Name: "tie-free-specialist-wins", SrcCrew: 12, SrcKinds: []string{G}, DefCrew: 20, DefShield: 0}},
		{"split-force", "capture", Fixture{Name: "split-force-two-ports", SrcCrew: 50, SrcKinds: []string{G, G, B, Br}, DefCrew: 30, DefShield: 10,
			Second: &Fixture{DefCrew: 25, DefShield: 0, DefKinds: []string{G}}}},
	}
	var out []Puzzle
	for i, x := range fx {
		f := x.f
		f.Seed, f.Players, f.Signalman = int64(100+i), 2, true
		g, targets, err := f.Build()
		if err != nil {
			continue
		}
		src := -1
		for _, o := range g.Ports {
			if o.Owner == 0 {
				src = o.ID
				break
			}
		}
		obj := Objective{Type: x.typ, Sources: []int{src}, Targets: []int{targets[0]}}
		if targets[1] >= 0 {
			obj.Targets = append(obj.Targets, targets[1])
		}
		out = append(out, Puzzle{Schema: SchemaVersion, ID: "reg-" + f.Name, Collection: "regression", Family: x.fam,
			Lineage: "regression-" + f.Name, Generator: GeneratorVersion + " regression",
			Input: Input{Position: Position{Fixture: &f}, Actor: 0, ActorName: "agent-1", Objective: obj, Reachability: "stress_only"}})
	}
	return out
}

// Extreme constructs n stress puzzles with MinSpecs..MaxSpecs attacking
// specialists (duplicates allowed) against random defences, kept when a
// package is needed (layered-assault) or nothing works (restraint).
func Extreme(n, minSpecs, maxSpecs int, opt Options) []Puzzle {
	opt = opt.defaults()
	rng := rand.New(rand.NewSource(opt.Seed + 11))
	var out []Puzzle
	for tries := 0; len(out) < n && tries < n*40; tries++ {
		k := minSpecs + rng.Intn(max(1, maxSpecs-minSpecs+1))
		f := Fixture{Name: fmt.Sprintf("x%d", tries), Seed: opt.Seed*1000 + int64(tries), Players: 2, Signalman: true,
			SrcCrew: 20 + rng.Intn(60), DefCrew: 30 + rng.Intn(80), DefShield: float64(rng.Intn(4) * 10)}
		for i := 0; i < k; i++ {
			f.SrcKinds = append(f.SrcKinds, fighterKinds[rng.Intn(len(fighterKinds))])
		}
		for i := 0; i < rng.Intn(4); i++ {
			f.DefKinds = append(f.DefKinds, []string{engine.SpGunner, engine.SpMarine, engine.SpBosun, engine.SpFireship}[rng.Intn(4)])
		}
		g, targets, err := f.Build()
		if err != nil {
			continue
		}
		src := -1
		for _, o := range g.Ports {
			if o.Owner == 0 {
				src = o.ID
				break
			}
		}
		fv, err := FightAt(g, 0, src, targets[0], Visible)
		if err != nil {
			continue
		}
		c := Solve(fv, opt.Budget)
		fam := family(fv, c, c)
		if fam != "layered-assault" && fam != "restraint" {
			continue
		}
		typ := "capture"
		if fam == "restraint" {
			typ = "restraint"
		}
		out = append(out, Puzzle{Schema: SchemaVersion, ID: fmt.Sprintf("ext-%d-%d", opt.Seed, tries), Collection: "extreme",
			Family: fam, Lineage: fmt.Sprintf("extreme-%d-%d", opt.Seed, tries/10),
			Generator: fmt.Sprintf("%s extreme seed %d", GeneratorVersion, opt.Seed),
			Input: Input{Position: Position{Fixture: &f}, Actor: 0, ActorName: "agent-1",
				Objective: Objective{Type: typ, Sources: []int{src}, Targets: []int{targets[0]}}, Reachability: "stress_only"}})
	}
	return out
}

// partners reports an active pact between a and b in an observation.
func partners(ob *engine.Observation, a, b int) bool {
	for _, k := range ob.Pacts {
		if k.Status == engine.PactActive && (k.A == a && k.B == b || k.A == b && k.B == a) {
			return true
		}
	}
	return false
}

// freeSpecs counts player p's free specialists besides the Commodore.
func freeSpecs(g *engine.Game, p int) int {
	n := 0
	for _, port := range g.Observe(p).Ports {
		if port.Owner != p {
			continue
		}
		for _, s := range port.Specs {
			if s.Owner == p && !s.Captive && s.Kind != engine.SpCommodore {
				n++
			}
		}
	}
	return n
}

// swappable lists player p's free non-combat specialists at its ports (not
// the Commodore), lowest ID first.
func swappable(g *engine.Game, p int) []int {
	var out []int
	for _, port := range g.Observe(p).Ports {
		if port.Owner != p {
			continue
		}
		for _, s := range port.Specs {
			if s.Owner == p && !s.Captive && s.Kind != engine.SpCommodore && !fighter(s.Kind) {
				out = append(out, s.ID)
			}
		}
	}
	sort.Ints(out)
	return out
}

// MineSplit finds split-force pilot puzzles in recorded games: an agent's
// port with eligible specialists and two visible enemy ports within reach
// that it can take together (by the joint search) but not with crew alone,
// so specialists and crew must be divided between two launches.
func MineSplit(recs []arena.GameRecord, mo MineOptions, limit int) []Puzzle {
	mo = mo.defaults()
	var out []Puzzle
	for gi, r := range recs {
		found := 0
		for t := 24.0; t < r.Hours-12 && len(out) < limit && found < 2; t += mo.EveryH {
			g := r.Rebuild(t)
			if g.Result != nil {
				break
			}
			for actor, pl := range g.Players {
				if !pl.Alive || !arena.IsAgent(pl.Name) || found >= 2 {
					continue
				}
				ob := g.Observe(actor)
				for _, sp := range ob.Mine() {
					var near []int
					for _, tp := range ob.Ports {
						if tp.Owner != engine.None && tp.Owner != actor && tp.Visible && travelH(g, sp.ID, tp.ID) <= mo.MaxTravelH &&
							!partners(ob, actor, tp.Owner) {
							near = append(near, tp.ID)
						}
					}
					for i := 0; i < len(near) && found < 2; i++ {
						for k := i + 1; k < len(near) && found < 2; k++ {
							fa, err1 := FightAt(g, actor, sp.ID, near[i], Visible)
							fb, err2 := FightAt(g, actor, sp.ID, near[k], Visible)
							if err1 != nil || err2 != nil || len(fa.Kinds) < 1 {
								continue
							}
							ca, cb := Solve(fa, mo.Budget), Solve(fb, mo.Budget)
							if !ca.Feasible || !cb.Feasible {
								continue
							}
							j := SolveJoint([]Fight{fa, fb}, []Certificate{ca, cb})
							crewOnlyBoth := ca.CrewOnly > 0 && cb.CrewOnly > 0 && ca.CrewOnly+cb.CrewOnly <= fa.Avail
							if !j.Feasible || crewOnlyBoth {
								continue
							}
							found++
							p := Puzzle{Schema: SchemaVersion, Collection: "natural", Family: "split-force",
								Lineage:   fmt.Sprintf("game-%d", r.Seed),
								Generator: fmt.Sprintf("%s split seed %d", GeneratorVersion, mo.Seed),
								Input: Input{Position: Position{Record: &recs[gi], Hour: t}, Actor: actor, ActorName: pl.Name,
									Objective: Objective{Type: "capture", Sources: []int{sp.ID, sp.ID}, Targets: []int{near[i], near[k]},
										Note: "take both ports this check-in: specialists and crew must be divided"},
									Reachability: "replay_verified"}}
							p.ID = fmt.Sprintf("split-%d-%04.0f-%d-%d-%d-%d", r.Seed, t, actor, sp.ID, near[i], near[k])
							out = append(out, p)
						}
					}
				}
			}
		}
	}
	return out
}
