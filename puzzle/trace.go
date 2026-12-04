package puzzle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"runtime/debug"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
)

// TraceSchema is the version of the decision trace (evaluate -trace).
const TraceSchema = 1

// TraceHeader is a trace file's first line.
type TraceHeader struct {
	Kind         string   `json:"kind"` // "header"
	Schema       int      `json:"schema_version"`
	Revision     string   `json:"code_revision"` // VCS revision of the build, when stamped
	Checkpoint   string   `json:"checkpoint"`
	TacticsRev   int      `json:"tactics_rev"`
	FeatureNames []string `json:"feature_names"` // attack head, in order
	Greedy       bool     `json:"greedy"`
	AttackHint   *float64 `json:"attack_hint,omitempty"`
	// How labels are made: see TraceOption.
	Labels string `json:"labels"`
}

// NewTraceHeader describes a trace made with these settings.
func NewTraceHeader(checkpoint string, greedy bool, hint *float64) TraceHeader {
	rev := "unknown"
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				rev = s.Value
			}
		}
	}
	return TraceHeader{Kind: "header", Schema: TraceSchema, Revision: rev, Checkpoint: checkpoint,
		TacticsRev: learner.TacticsSpec().Rev, FeatureNames: policy.AttackFeatureNames, Greedy: greedy, AttackHint: hint,
		Labels: labelDoc}
}

const labelDoc = "static_*: the static fight on the actor's observation (visible defenders at arrival); " +
	"engine_*: the launch played forward on a clone of the true state, every other seat idle (orders already given still execute), " +
	"until the actor has nothing at sea or the horizon; no_escort: the option's own crew and package; " +
	"best_escort: crew-only options with any multiset of the source's free combat specialists (an upper bound; search capped); " +
	"pipeline: the real agent replays its earlier picks, is forced to this option, then decides the rest itself (greedy), " +
	"on a clone; win = the target ends the actor's and it didn't in the baseline (the actor launching nothing at all). " +
	"Engine labels see the true state (hidden defenders included): they are ex-post labels, not observation-safe."

// TraceDecision is one attack decision of the actor's check-in.
type TraceDecision struct {
	Kind       string  `json:"kind"` // "decision"
	PuzzleID   string  `json:"puzzle_id"`
	Collection string  `json:"collection"`
	Family     string  `json:"family"`
	Split      string  `json:"split"`
	Lineage    string  `json:"lineage"` // source game or template: the grouping unit
	RecordRef  string  `json:"record_ref,omitempty"`
	Objective  string  `json:"objective"` // capture | restraint
	Targets    []int   `json:"targets"`
	Feasible   bool    `json:"engine_feasible"`
	KnifeEdge  bool    `json:"knife_edge"`
	Agent      string  `json:"agent"`
	NetHash    string  `json:"net_hash"` // the agent's tactics network
	Seed       int64   `json:"seed"`
	Hour       float64 `json:"hour"`
	Pick       int     `json:"pick"` // which attack decision of the check-in (0 = first)
	Temp       float64 `json:"temperature"`
	Chosen     int     `json:"chosen"`
	Argmax     int     `json:"argmax"`
	// Baseline: the actor launches nothing at all; did a target end its
	// anyway (ships already at sea)?
	BaselineCaptured bool          `json:"baseline_captured"`
	Options          []TraceOption `json:"options"`
}

// TraceOption is one option with its scores and labels.
type TraceOption struct {
	Index    int       `json:"index"`
	Class    string    `json:"class"` // hold | crew | package | reserve_crew | reserve_package
	Src      int       `json:"src"`
	Target   int       `json:"target"`
	AtTarget bool      `json:"at_target"` // an objective target
	Crew     int       `json:"crew"`
	SpecIDs  []int     `json:"spec_ids,omitempty"`
	Hint     bool      `json:"hint"`
	Features []float64 `json:"features"` // as built by the policy (before any diagnostic scaling)
	Lin      float64   `json:"lin"`      // score parts on the features the network saw
	Hidden   float64   `json:"hidden"`
	Score    float64   `json:"score"`     // Lin+Hidden; probability ∝ exp(Score/temperature)
	HintPart float64   `json:"hint_part"` // the hint's direct linear contribution (its effect through the hidden layer isn't separable)
	P        float64   `json:"p"`
	Selected bool      `json:"selected"`
	// Labels: win | lose | unknown | n/a (with Why for unknown and n/a).
	StaticNoEscort   Label `json:"static_no_escort"`
	StaticBestEscort Label `json:"static_best_escort"`
	EngineNoEscort   Label `json:"engine_no_escort"`
	EngineBestEscort Label `json:"engine_best_escort"`
	Pipeline         Label `json:"pipeline"`
	// What the pipeline continuation did (for hold too).
	PipelineCaptured  bool `json:"pipeline_captured"`   // the target ended the actor's
	PipelineSpecsLost int  `json:"pipeline_specs_lost"` // the actor's specialists captive at the end, beyond the baseline
}

// Label is one label of an option.
type Label struct {
	Status string `json:"status"`
	Why    string `json:"why,omitempty"`
}

func lbl(win bool) Label {
	if win {
		return Label{Status: "win"}
	}
	return Label{Status: "lose"}
}

// rawDecision is a decision as the traced play made it.
type rawDecision struct {
	pick   int
	cands  []policy.Candidate
	p      []float64
	chosen int
}

// maxEscortTries caps the best-escort search per option (multisets of the
// source's specialists); beyond it the label is unknown.
const maxEscortTries = 64

func buildTrace(pz Puzzle, g *engine.Game, l arena.Lineup, seed int64, greedy bool, hint *float64, raw []rawDecision, pol *policy.Policy) []TraceDecision {
	in := pz.Input
	smp, _ := pol.Learner.(*learner.Sampler)
	if smp == nil {
		return nil
	}
	nb, _ := json.Marshal(smp.Net)
	h := sha256.Sum256(nb)
	netHash := hex.EncodeToString(h[:8])
	temp := smp.Temp
	if temp <= 0 {
		temp = 1
	}
	targets := map[int]bool{}
	for _, t := range in.Objective.Targets {
		targets[t] = true
	}
	horizon := in.Objective.Horizon
	cseed := seed ^ 0x7ace // the label clones' own random stream
	baseCaptured := false
	for t := range targets {
		baseCaptured = baseCaptured || ownedAfter(g, in.Actor, nil, cseed, horizon, t)
	}
	base := pipelineRun(pz, g, l, seed, hint, nil, nil, -1, -1)
	// the choices made at each pick, to replay them before a forced one,
	// and how many options each had, to check the replay stays on track
	var played, lens []int
	for _, d := range raw {
		played, lens = append(played, d.chosen), append(lens, len(d.cands))
	}
	var out []TraceDecision
	for di, d := range raw {
		td := TraceDecision{Kind: "decision", PuzzleID: pz.ID, Collection: pz.Collection, Family: pz.Family, Split: pz.Split,
			Lineage: pz.Lineage, RecordRef: in.Position.RecordRef, Objective: in.Objective.Type, Targets: in.Objective.Targets,
			Feasible: pz.Answer.Feasible, KnifeEdge: pz.Answer.KnifeEdge, Agent: in.ActorName, NetHash: netHash, Seed: seed,
			Hour: g.T, Pick: d.pick, Temp: temp, Chosen: d.chosen, BaselineCaptured: baseCaptured}
		for i, q := range d.p {
			if q > d.p[td.Argmax] {
				td.Argmax = i
			}
		}
		for i, c := range d.cands {
			o := TraceOption{Index: i, Src: c.Src, Target: c.Port, AtTarget: targets[c.Port], Crew: c.Need, SpecIDs: c.Specs,
				Hint: c.Features[policy.FeatHint] > 0, Features: append([]float64(nil), c.Features...), P: d.p[i], Selected: i == d.chosen}
			o.Class = classOf(c)
			x := o.Features
			if sc, ok := smp.Scale[int(policy.HeadAttack)]; ok && sc.By != 1 {
				x = append([]float64(nil), x...)
				x[sc.Feature] *= sc.By
			}
			o.Lin, o.Hidden = smp.Net.ScoreParts(int(policy.HeadAttack), x)
			o.Score = o.Lin + o.Hidden
			o.HintPart = smp.Net.Heads[policy.HeadAttack].Lin[policy.FeatHint] * x[policy.FeatHint]
			if c.Port < 0 {
				na := Label{Status: "n/a", Why: "hold: launch nothing"}
				o.StaticNoEscort, o.StaticBestEscort, o.EngineNoEscort, o.EngineBestEscort, o.Pipeline = na, na, na, na, na
			} else {
				o.StaticNoEscort, o.StaticBestEscort = staticLabels(g, in.Actor, c)
				o.EngineNoEscort, o.EngineBestEscort = engineLabels(g, in.Actor, c, cseed, horizon, baseCaptured)
			}
			pr := pipelineRun(pz, g, l, seed, hint, played[:di], lens[:di+1], di, i)
			switch {
			case pr.diverged:
				o.Pipeline = Label{Status: "unknown", Why: "the forced replay didn't reach the same decision"}
			case c.Port < 0:
				// hold keeps its label n/a; the outcome is still recorded
			case baseCaptured:
				o.Pipeline = Label{Status: "unknown", Why: "a target ends the actor's even if it launches nothing"}
			default:
				o.Pipeline = lbl(pr.captured[c.Port])
			}
			o.PipelineCaptured = c.Port >= 0 && pr.captured[c.Port]
			o.PipelineSpecsLost = pr.specsLost - base.specsLost
			td.Options = append(td.Options, o)
		}
		out = append(out, td)
	}
	return out
}

func classOf(c policy.Candidate) string {
	if c.Port < 0 {
		return "hold"
	}
	pkg := len(c.Specs) > 0
	switch {
	case c.Reserve > 0 && pkg:
		return "reserve_package"
	case c.Reserve > 0:
		return "reserve_crew"
	case pkg:
		return "package"
	}
	return "crew"
}

// staticLabels: the static fight on the actor's observation, with the
// option's own package, and (crew-only options) with the best set of the
// source's free combat specialists the escort could add.
func staticLabels(g *engine.Game, actor int, c policy.Candidate) (noEsc, best Label) {
	f, err := FightAt(g, actor, c.Src, c.Port, Visible)
	if err != nil {
		u := Label{Status: "unknown", Why: err.Error()}
		return u, u
	}
	var kinds []string
	for _, id := range c.Specs {
		kinds = append(kinds, kindOf(g, id))
	}
	noEsc = lbl(engine.PredictPortFight(c.Need, kinds, f.DefCrew, f.DefKinds, f.ShieldOn, f.Shield).AttackerWins)
	if len(c.Specs) > 0 {
		return noEsc, noEsc
	}
	w, _ := reaches(g, actor, c)
	return noEsc, lbl(w)
}

// engineLabels play the option forward on clones of the true state.
func engineLabels(g *engine.Game, actor int, c policy.Candidate, seed int64, horizon float64, baseCaptured bool) (noEsc, best Label) {
	if baseCaptured {
		u := Label{Status: "unknown", Why: "a target ends the actor's even if it launches nothing"}
		return u, u
	}
	try := func(specs []int) bool {
		v := Verify(g, actor, []Launch{{Src: c.Src, Target: c.Port, Crew: c.Need, SpecIDs: specs}}, seed, horizon)
		return v.Accepted && len(v.Captured) == 1 && v.Captured[0]
	}
	noEsc = lbl(try(c.Specs))
	if len(c.Specs) > 0 || noEsc.Status == "win" {
		return noEsc, noEsc
	}
	f, err := FightAt(g, actor, c.Src, c.Port, Visible)
	if err != nil {
		return noEsc, Label{Status: "unknown", Why: err.Error()}
	}
	gs := groups(f)
	sets := multisets(gs)
	if len(sets) > maxEscortTries {
		return noEsc, Label{Status: "unknown", Why: fmt.Sprintf("%d specialist sets, above the cap of %d", len(sets), maxEscortTries)}
	}
	for _, counts := range sets {
		if _, ids := kindsOf(gs, counts); len(ids) > 0 && try(ids) {
			return noEsc, Label{Status: "win"}
		}
	}
	return noEsc, Label{Status: "lose"}
}

// ownedAfter: does port t end the actor's when it makes these launches?
func ownedAfter(g *engine.Game, actor int, launches []Launch, seed int64, horizon float64, t int) bool {
	bots := make([]engine.Bot, len(g.Players))
	for i := range bots {
		bots[i] = idle{}
	}
	lc := &launcher{plans: launches}
	bots[actor] = lc
	c := g.Clone(seed, bots)
	runActor(c, actor, horizon)
	return c.Ports[t].Owner == actor
}

// runActor steps a clone until the actor has nothing at sea or pending
// (after the launch delay), or the horizon.
func runActor(c *engine.Game, actor int, horizon float64) {
	start := c.T
	c.Step()
	for c.Result == nil && c.T-start < horizon {
		busy := len(c.PendingFor(actor)) > 0
		for _, s := range c.Ships {
			busy = busy || s.Owner == actor
		}
		if !busy && c.T > start+c.Cfg.LaunchDelayH+c.Cfg.TickH {
			break
		}
		c.Step()
	}
}

type pipelineResult struct {
	captured  map[int]bool
	specsLost int
	diverged  bool
}

// pipelineRun plays the real agent (greedy, with the traced play's hint
// factor) at the puzzle's check-in on a clone made with the traced play's
// seed: attack picks before `at` replay `replay`, pick `at` is forced to
// option `idx`, everything after is the agent's own choice. lens are the
// option counts the traced play saw at picks 0..at; a different count means
// the replay left the traced path. at < 0: the actor stays idle (baseline).
func pipelineRun(pz Puzzle, g *engine.Game, l arena.Lineup, seed int64, hint *float64, replay, lens []int, at, idx int) pipelineResult {
	in := pz.Input
	bots := make([]engine.Bot, len(g.Players))
	for i := range bots {
		bots[i] = idle{}
	}
	f := &forcer{replay: replay, lens: lens, at: at, idx: idx}
	if at >= 0 {
		a := arena.AgentSeat(in.ActorName, l, nil, seed, true)
		if hint != nil {
			arena.SetAttackHint(a, *hint)
		}
		pol := arena.TacticsOf(a)
		smp, _ := pol.Learner.(*learner.Sampler)
		f.inner = smp
		pol.Learner = f
		bots[in.Actor] = &oneShot{a: a}
	}
	c := g.Clone(seed, bots)
	runActor(c, in.Actor, in.Objective.Horizon)
	out := pipelineResult{captured: map[int]bool{}, diverged: f.diverged || at >= 0 && !f.forced}
	for _, p := range c.Ports {
		out.captured[p.ID] = p.Owner == in.Actor
		out.specsLost += captives(p.Specs, in.Actor)
	}
	for _, s := range c.Ships {
		out.specsLost += captives(s.Specs, in.Actor)
	}
	return out
}

func captives(list []*engine.Specialist, owner int) int {
	n := 0
	for _, x := range list {
		if x.Owner == owner && !x.Free() && !x.Dead {
			n++
		}
	}
	return n
}

// forcer is a policy.Learner that replays earlier attack picks, forces one,
// and otherwise asks the agent's own (greedy) network.
type forcer struct {
	inner        *learner.Sampler
	replay, lens []int
	at, idx, n   int
	forced       bool
	diverged     bool
}

func (f *forcer) Pick(h policy.Head, opts [][]float64) int { return f.PickState(h, opts, nil) }

func (f *forcer) PickState(h policy.Head, opts [][]float64, state []float64) int {
	if h == policy.HeadAttack {
		k := f.n
		f.n++
		if k < len(f.lens) && f.lens[k] != len(opts) {
			f.diverged = true
		}
		switch {
		case k < len(f.replay):
			if f.replay[k] >= len(opts) {
				f.diverged = true
				return len(opts) - 1
			}
			return f.replay[k]
		case k == f.at:
			if f.idx >= len(opts) {
				f.diverged = true
				return len(opts) - 1
			}
			f.forced = true
			return f.idx
		}
	}
	if f.inner == nil {
		return len(opts) - 1
	}
	return f.inner.PickState(h, opts, state)
}

// check that probabilities in a decision match its scores.
func (d TraceDecision) reconcile() error {
	mx := math.Inf(-1)
	for _, o := range d.Options {
		if diff := math.Abs(o.Lin + o.Hidden - o.Score); diff > 1e-9 {
			return fmt.Errorf("option %d: parts %v + %v != score %v", o.Index, o.Lin, o.Hidden, o.Score)
		}
		mx = math.Max(mx, o.Score/d.Temp)
	}
	z := 0.0
	for _, o := range d.Options {
		z += math.Exp(o.Score/d.Temp - mx)
	}
	sum := 0.0
	for _, o := range d.Options {
		p := math.Exp(o.Score/d.Temp-mx) / z
		if math.Abs(p-o.P) > 1e-9 {
			return fmt.Errorf("option %d: softmax %v, played %v", o.Index, p, o.P)
		}
		sum += o.P
	}
	if math.Abs(sum-1) > 1e-9 {
		return fmt.Errorf("probabilities sum to %v", sum)
	}
	return nil
}
