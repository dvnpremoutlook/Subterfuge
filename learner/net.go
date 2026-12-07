// Package learner holds the agents' trained networks and their trainer. Two
// models use it: tactics (attack, rig and hire choices, policy.Learner) and
// diplomacy (pacts, betrayals and how to regard each player, in package
// diplomat). Both are small and pure Go, so they train on the CPU, and both
// learn by self-play policy gradient (PPO) from finished games.
//
// A model is a set of decision heads. Each head scores every option with
//
//	score(x) = lin·x + out·tanh(W·x + b)
//
// and picks by softmax sampling. A fresh network has lin set to follow a
// hand-written reference (each head's "heuristic" feature) and out = 0, so it
// starts at the reference's strength and learns corrections from there.
package learner

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"

	"tidebound/policy"
)

// Hidden is the hidden layer width of the value heads, and of the policy
// heads unless a network says otherwise (Net.Width; the capacity experiment).
const Hidden = 32

// HeadDef names a decision head and its option features.
type HeadDef struct {
	Name     string   `json:"name"`
	Features []string `json:"features"`
}

// Spec defines a model: its name and its heads, by head index.
type Spec struct {
	Model string
	Heads []HeadDef
	// Init are starting linear weights by feature name, applied in every head
	// that has the feature ("heuristic" defaults to 3).
	Init map[string]float64
	// Rev is bumped when a head's features change: stored networks of
	// another revision start over, unless From lists that revision.
	Rev int
	// From are earlier revisions a stored network can be migrated from
	// (Upgrade): weights carry over by head and feature name.
	From []Spec
	// State names a summary of the player's situation that the value heads
	// read besides a decision's mean option (policy.StateNames); the policy
	// heads don't see it.
	State []string
	// Critic names the critic features a decision records
	// (policy.CriticNames: State, then extras only the residual critic
	// reads). The value heads read the first len(State) of them.
	Critic []string
}

// valueFeatures are the inputs of head h's value estimate.
func (s Spec) valueFeatures(h int) []string {
	return append(append([]string(nil), s.Heads[h].Features...), s.State...)
}

// valueInput is a decision's value-estimate input: its mean option, then
// the situation (zeros where it wasn't recorded).
func valueInput(opts [][]float64, state []float64, nState int) []float64 {
	x := meanOption(opts)
	if nState == 0 {
		return x
	}
	st := make([]float64, nState)
	copy(st, state)
	return append(x, st...)
}

// TacticsSpec is the tactics model (heads indexed by policy.Head).
//
// Revision 1 added the escort head (specialists go along with launches) and
// the hire head's context features. Revision 2 added specialist packages to
// the attack head and the place head (moving specialists between my ports).
// Revision 3 gave the value heads the player's situation (policy.StateNames).
// Revision 4 added attacks that commit the source's reserve and the
// hidden-defenders feature to the attack head. Networks of revisions 0 to 3
// migrate (new features start at zero weight).
func TacticsSpec() Spec {
	s := Spec{Model: "tactics", Rev: 4, Init: map[string]float64{"heuristic": 3, "hostility": 1}, State: policy.StateNames, Critic: policy.CriticNames}
	for h := policy.Head(0); h < policy.NumHeads; h++ {
		s.Heads = append(s.Heads, HeadDef{Name: policy.HeadNames[h], Features: policy.FeatureNamesOf(h)})
	}
	v3 := Spec{Model: s.Model, Rev: 3, Init: s.Init, State: s.State} // before reserve attacks and hidden defenders
	for _, hd := range s.Heads {
		if hd.Name == "attack" {
			hd.Features = policy.AttackFeatureNamesV2
		}
		v3.Heads = append(v3.Heads, hd)
	}
	v2 := Spec{Model: s.Model, Rev: 2, Init: s.Init, Heads: v3.Heads} // before the value heads read the situation
	v1 := Spec{Model: s.Model, Rev: 1, Init: s.Init, Heads: []HeadDef{
		{Name: "attack", Features: policy.AttackFeatureNamesV1},
		{Name: "rig", Features: policy.FeatureNamesOf(policy.HeadRig)},
		{Name: "hire", Features: policy.FeatureNamesOf(policy.HeadHire)},
		{Name: "escort", Features: policy.FeatureNamesOf(policy.HeadEscort)},
	}}
	v0 := Spec{Model: s.Model, Init: s.Init, Heads: []HeadDef{
		{Name: "attack", Features: policy.AttackFeatureNamesV1},
		{Name: "rig", Features: policy.FeatureNamesOf(policy.HeadRig)},
		{Name: "hire", Features: policy.HireFeatureNamesV0},
	}}
	s.From = []Spec{v3, v2, v1, v0}
	return s
}

// ForAgent is spec for one agent's own copy of the model, named
// "<model>/<agent>" (each agent has its own networks).
func (s Spec) ForAgent(agent string) Spec {
	c := s
	c.Model = s.Model + "/" + agent
	c.From = nil
	for _, f := range s.From {
		c.From = append(c.From, f.ForAgent(agent))
	}
	return c
}

// Base is the model name without an agent ("tactics/agent-3" -> "tactics").
func Base(model string) string {
	for i := 0; i < len(model); i++ {
		if model[i] == '/' {
			return model[:i]
		}
	}
	return model
}

// HeadNet is one decision head.
type HeadNet struct {
	In  int         `json:"in"`
	Lin []float64   `json:"lin"` // [In]
	W   [][]float64 `json:"w"`   // [width][In]
	B   []float64   `json:"b"`   // [width]
	Out []float64   `json:"out"` // [width]
}

// Net is one model's weights.
type Net struct {
	Model   string     `json:"model"`
	Rev     int        `json:"rev,omitempty"` // the spec revision it was made for
	Version int        `json:"version"`
	Games   int        `json:"games"` // games trained on so far
	Heads   []*HeadNet `json:"heads"`
	// Values estimate, per head, how a decision's seat will finish relative
	// to the table (in standard deviations), from the mean of the decision's
	// option features: what is common to all options is the situation. The
	// trainer credits each decision with how much better its seat did than
	// that estimate, so a choice made from an already-won position counts
	// for less than one that turned a game around.
	Values []*HeadNet `json:"values"`
	// Res is the residual state critic (critic experiment treatment;
	// residual.go), nil otherwise. Value estimates only: play never reads it.
	Res *Residual `json:"res,omitempty"`
	// Width is the policy heads' hidden width when it isn't Hidden (the
	// capacity experiment; WidenActor). The value heads stay at Hidden.
	Width int `json:"width,omitempty"`
}

// ActorWidth is the policy heads' hidden width.
func (n *Net) ActorWidth() int {
	if n.Width > 0 {
		return n.Width
	}
	return Hidden
}

// New returns a fresh network for spec that imitates its reference.
func New(spec Spec, seed int64) *Net {
	rng := rand.New(rand.NewSource(seed))
	n := &Net{Model: spec.Model, Rev: spec.Rev}
	init := spec.Init
	if init == nil {
		init = map[string]float64{"heuristic": 3}
	}
	for _, hd := range spec.Heads {
		in := len(hd.Features)
		hn := &HeadNet{In: in, Lin: make([]float64, in), B: make([]float64, Hidden), Out: make([]float64, Hidden)}
		for i := 0; i < Hidden; i++ {
			row := make([]float64, in)
			for j := range row {
				row[j] = rng.NormFloat64() / math.Sqrt(float64(in))
			}
			hn.W = append(hn.W, row)
		}
		for j, name := range hd.Features {
			if w, ok := init[name]; ok {
				hn.Lin[j] = w
			}
		}
		n.Heads = append(n.Heads, hn)
		vin := in + len(spec.State)
		vn := &HeadNet{In: vin, Lin: make([]float64, vin), B: make([]float64, Hidden), Out: make([]float64, Hidden)}
		for i := 0; i < Hidden; i++ {
			row := make([]float64, vin)
			for j := range row {
				row[j] = rng.NormFloat64() / math.Sqrt(float64(vin))
			}
			vn.W = append(vn.W, row)
		}
		n.Values = append(n.Values, vn) // starts at 0: no estimate yet
	}
	return n
}

// all lists the policy heads, then the value heads.
func (n *Net) all() []*HeadNet { return append(append([]*HeadNet(nil), n.Heads...), n.Values...) }

// meanOption is the elementwise mean of a decision's options.
func meanOption(opts [][]float64) []float64 {
	m := make([]float64, len(opts[0]))
	for _, x := range opts {
		for j, v := range x {
			m[j] += v
		}
	}
	for j := range m {
		m[j] /= float64(len(opts))
	}
	return m
}

// Clone deep-copies the network.
func (n *Net) Clone() *Net {
	b, _ := json.Marshal(n)
	var c Net
	_ = json.Unmarshal(b, &c)
	return &c
}

// Compatible reports whether the network matches spec's heads and features
// (a stored network from older code may not).
func (n *Net) Compatible(spec Spec) bool {
	if n == nil {
		return false
	}
	if n.Model != "" && n.Model != spec.Model || n.Rev != spec.Rev || len(n.Heads) != len(spec.Heads) || len(n.Values) != len(spec.Heads) {
		return false
	}
	for h, hn := range n.Heads {
		if hn == nil || hn.In != len(spec.Heads[h].Features) || len(hn.W) != n.ActorWidth() {
			return false
		}
		if vn := n.Values[h]; vn == nil || vn.In != len(spec.Heads[h].Features)+len(spec.State) {
			return false
		}
	}
	return n.Res == nil || n.Res.In == spec.residualIn() && len(n.Res.Out) == len(spec.Heads)
}

// Validate checks that n fits spec completely (every policy and value head,
// every weight array, all values finite), without panicking on a malformed
// network.
func (n *Net) Validate(spec Spec) error {
	if n == nil {
		return fmt.Errorf("no network")
	}
	if !n.Compatible(spec) {
		return fmt.Errorf("%s: network does not fit the model (revision %d, want %d)", spec.Model, n.Rev, spec.Rev)
	}
	for g, group := range [][]*HeadNet{n.Heads, n.Values} {
		for h, hn := range group {
			in := len(spec.Heads[h].Features)
			if g == 1 {
				in += len(spec.State)
			}
			width := n.ActorWidth()
			if g == 1 {
				width = Hidden
			}
			if hn == nil || hn.In != in || len(hn.Lin) != in || len(hn.B) != width || len(hn.Out) != width || len(hn.W) != width {
				return fmt.Errorf("%s: head %s is malformed", spec.Model, spec.Heads[h].Name)
			}
			vals := append(append(append([]float64(nil), hn.Lin...), hn.B...), hn.Out...)
			for _, row := range hn.W {
				if len(row) != in {
					return fmt.Errorf("%s: head %s is malformed", spec.Model, spec.Heads[h].Name)
				}
				vals = append(vals, row...)
			}
			for _, v := range vals {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return fmt.Errorf("%s: head %s has a non-finite weight", spec.Model, spec.Heads[h].Name)
				}
			}
		}
	}
	if n.Res != nil {
		return n.Res.fits(spec)
	}
	return nil
}

// CanUpgrade reports whether n is an earlier revision Upgrade can migrate.
func (s Spec) CanUpgrade(n *Net) bool { return n != nil && s.from(n) != nil }

func (s Spec) from(n *Net) *Spec {
	for i := range s.From {
		if n.Compatible(s.From[i]) {
			return &s.From[i]
		}
	}
	return nil
}

// Upgrade migrates n, a network of an earlier revision listed in s.From, to
// s: every head and feature that exists in both keeps its weights (so those
// heads score exactly as before); new features start with zero weight and
// new heads start fresh, imitating their hint. Version and games carry on.
func (s Spec) Upgrade(n *Net, seed int64) (*Net, bool) {
	old := s.from(n)
	if old == nil || n.Validate(*old) != nil {
		return nil, false
	}
	out := New(s, seed)
	out.Version, out.Games = n.Version, n.Games
	if n.Width > 0 && n.Width != Hidden { // a widened network keeps its width (rows are then copied one to one)
		if _, err := out.WidenActor(n.Width); err != nil {
			return nil, false
		}
	}
	for h, hd := range s.Heads {
		oh := -1
		for k, od := range old.Heads {
			if od.Name == hd.Name {
				oh = k
			}
		}
		if oh < 0 {
			continue // a new head: fresh
		}
		for g, pair := range [][2]*HeadNet{{out.Heads[h], n.Heads[oh]}, {out.Values[h], n.Values[oh]}} {
			dst, src := pair[0], pair[1]
			names, oldNames := hd.Features, old.Heads[oh].Features
			if g == 1 { // value heads also read the situation
				names, oldNames = s.valueFeatures(h), old.valueFeatures(oh)
			}
			oidx := map[string]int{}
			for k, name := range oldNames {
				oidx[name] = k
			}
			copy(dst.B, src.B)
			copy(dst.Out, src.Out)
			for j, name := range names {
				k, ok := oidx[name]
				if !ok {
					dst.Lin[j] = 0
					for i := range dst.W {
						dst.W[i][j] = 0
					}
					continue
				}
				dst.Lin[j] = src.Lin[k]
				for i := range dst.W {
					dst.W[i][j] = src.W[i][k]
				}
			}
		}
	}
	return out, true
}

// forward returns the score and hidden activations for x.
func (hn *HeadNet) forward(x []float64) (float64, []float64) {
	return hn.forwardInto(x, make([]float64, len(hn.B)))
}

// forwardInto is forward writing the hidden activations into h (the head's
// width). Units are added in index order, so units appended by WidenActor
// (zero output weights) add exactly 0 after the original ones.
func (hn *HeadNet) forwardInto(x, h []float64) (float64, []float64) {
	s := 0.0
	for j, v := range x {
		s += hn.Lin[j] * v
	}
	for i := range hn.B {
		z := hn.B[i]
		for j, v := range x {
			z += hn.W[i][j] * v
		}
		h[i] = math.Tanh(z)
		s += hn.Out[i] * h[i]
	}
	return s, h
}

// probs is the softmax over options.
func (hn *HeadNet) probs(opts [][]float64) ([]float64, [][]float64) { return hn.probsT(opts, 1) }

// probsT is the softmax at temperature temp (lower = closer to the best).
func (hn *HeadNet) probsT(opts [][]float64, temp float64) ([]float64, [][]float64) {
	scores := make([]float64, len(opts))
	hidden := make([][]float64, len(opts))
	w := len(hn.B)
	buf := make([]float64, len(opts)*w) // one allocation for every option's activations
	mx := math.Inf(-1)
	for i, x := range opts {
		scores[i], hidden[i] = hn.forwardInto(x, buf[i*w:(i+1)*w:(i+1)*w])
		scores[i] /= temp
		mx = math.Max(mx, scores[i])
	}
	sum := 0.0
	for i := range scores {
		scores[i] = math.Exp(scores[i] - mx)
		sum += scores[i]
	}
	for i := range scores {
		scores[i] /= sum
	}
	return scores, hidden
}

// Probs is the softmax over options for head h (for tests and tools).
func (n *Net) Probs(h int, opts [][]float64) []float64 {
	p, _ := n.Heads[h].probs(opts)
	return p
}

// Step is one recorded decision.
type Step struct {
	Head    int
	Options [][]float64
	Chosen  int
	P       float64   // probability of the chosen option when it was played
	State   []float64 // the player's situation (Spec.State), for the value estimate only
}

// Sampler plays one seat with a (frozen) network and records its decisions.
// It implements policy.Learner; other models call PickHead.
type Sampler struct {
	Net   *Net
	Rng   *rand.Rand
	Steps []Step
	// Greedy takes the most likely option instead of sampling (evaluation).
	Greedy bool
	// NoRecord plays without keeping steps (opponents in training).
	NoRecord bool
	// Temp below 1 plays closer to the best choice (recorded games); 0 = 1.
	// Steps are only recorded at temperature 1 (training).
	Temp float64
	// Hint, for evaluation, makes heads play their hint: head → index of
	// its "heuristic" feature; the option with it set is taken.
	Hint map[int]int
	// Scale, for evaluation and experiments, multiplies one input feature
	// of a head's options before the network scores them: head → feature
	// and factor (e.g. the attack head's hint × 0.5). Recorded steps keep
	// the scaled options, so training would see what was played.
	Scale map[int]FeatureScale
	// Probe, when set, is told every decision the network makes: the
	// options as scored, each option's probability at the temperature
	// played (1 when greedy) and the choice. Diagnostics only.
	Probe func(head int, opts [][]float64, p []float64, chosen int)
}

// FeatureScale is one Sampler.Scale entry.
type FeatureScale struct {
	Feature int
	By      float64
}

// Pick implements policy.Learner.
func (s *Sampler) Pick(h policy.Head, opts [][]float64) int { return s.PickHead(int(h), opts) }

// PickState implements policy.StateLearner: Pick, recording the player's
// situation with the decision.
func (s *Sampler) PickState(h policy.Head, opts [][]float64, state []float64) int {
	return s.pickHead(int(h), opts, state)
}

// PickHeadState is PickHead recording the player's situation (diplomacy).
func (s *Sampler) PickHeadState(h int, opts [][]float64, state []float64) int {
	return s.pickHead(h, opts, state)
}

// PickHead chooses one option with head h.
func (s *Sampler) PickHead(h int, opts [][]float64) int { return s.pickHead(h, opts, nil) }

func (s *Sampler) pickHead(h int, opts [][]float64, state []float64) int {
	if len(opts) == 0 {
		return -1
	}
	if k, ok := s.Hint[h]; ok {
		for i, x := range opts {
			if x[k] > 0 {
				return i
			}
		}
		return len(opts) - 1
	}
	if sc, ok := s.Scale[h]; ok && sc.By != 1 {
		scaled := make([][]float64, len(opts))
		for i, x := range opts {
			y := append([]float64(nil), x...)
			if sc.Feature >= 0 && sc.Feature < len(y) {
				y[sc.Feature] *= sc.By
			}
			scaled[i] = y
		}
		opts = scaled
	}
	temp := s.Temp
	if temp <= 0 {
		temp = 1
	}
	p, _ := s.Net.Heads[h].probsT(opts, temp)
	i := 0
	if s.Greedy {
		for j := range p {
			if p[j] > p[i] {
				i = j
			}
		}
	} else {
		r := s.Rng.Float64()
		for i = 0; i < len(p)-1; i++ {
			if r -= p[i]; r < 0 {
				break
			}
		}
	}
	if s.Probe != nil {
		s.Probe(h, opts, p, i)
	}
	if len(opts) > 1 && !s.NoRecord && !s.Greedy && temp == 1 { // single-option "decisions" teach nothing
		s.Steps = append(s.Steps, Step{Head: h, Options: opts, Chosen: i, P: p[i], State: state})
	}
	return i
}

// ScoreParts splits head h's score for one option x into its linear part
// (Lin·x) and its hidden part (Out·tanh(W·x+B)); their sum is the score the
// head turns into probabilities (divided by the temperature). Diagnostics.
func (n *Net) ScoreParts(h int, x []float64) (lin, hidden float64) {
	hn := n.Heads[h]
	for j, v := range x {
		lin += hn.Lin[j] * v
	}
	total, _ := hn.forward(x)
	return lin, total - lin
}
