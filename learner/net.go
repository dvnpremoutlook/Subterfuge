// Package learner is the trained tactics network: it makes the policy's
// attack, rig and hire choices (policy.Learner) and learns from finished
// games by policy gradient. It is small and pure Go, so it trains on the CPU
// between games while the GPU serves the diplomacy LLM.
//
// Each head scores every option with
//
//	score(x) = lin·x + out·tanh(W·x + b)
//
// and picks by softmax sampling. A fresh network has lin set to follow the
// hand-written policy (its "heuristic" feature) and out = 0, so it starts at
// heuristic strength and learns corrections from there.
package learner

import (
	"encoding/json"
	"math"
	"math/rand"

	"tidebound/policy"
)

// Hidden is the hidden layer width.
const Hidden = 32

// HeadNet is one decision head.
type HeadNet struct {
	In  int         `json:"in"`
	Lin []float64   `json:"lin"` // [In]
	W   [][]float64 `json:"w"`   // [Hidden][In]
	B   []float64   `json:"b"`   // [Hidden]
	Out []float64   `json:"out"` // [Hidden]
}

// Net is every head, by policy.Head.
type Net struct {
	Version int        `json:"version"`
	Games   int        `json:"games"` // games trained on so far
	Heads   []*HeadNet `json:"heads"`
}

// New returns a network that starts by imitating the heuristic.
func New(seed int64) *Net {
	rng := rand.New(rand.NewSource(seed))
	n := &Net{}
	for h := policy.Head(0); h < policy.NumHeads; h++ {
		in := policy.FeatureCount(h)
		hn := &HeadNet{In: in, Lin: make([]float64, in), B: make([]float64, Hidden), Out: make([]float64, Hidden)}
		for i := 0; i < Hidden; i++ {
			row := make([]float64, in)
			for j := range row {
				row[j] = rng.NormFloat64() / math.Sqrt(float64(in))
			}
			hn.W = append(hn.W, row)
		}
		names := policy.FeatureNamesOf(h)
		for j, name := range names {
			switch name {
			case "heuristic":
				hn.Lin[j] = 3 // ~80-90% the heuristic's choice at first
			case "hostility":
				hn.Lin[j] = 1 // the diplomat's hostility counts from the start
			}
		}
		n.Heads = append(n.Heads, hn)
	}
	return n
}

// Clone deep-copies the network.
func (n *Net) Clone() *Net {
	b, _ := json.Marshal(n)
	var c Net
	_ = json.Unmarshal(b, &c)
	return &c
}

// Compatible reports whether the network matches the current feature sets
// (a stored network from older code is not).
func (n *Net) Compatible() bool {
	if len(n.Heads) != int(policy.NumHeads) {
		return false
	}
	for h, hn := range n.Heads {
		if hn.In != policy.FeatureCount(policy.Head(h)) || len(hn.W) != Hidden {
			return false
		}
	}
	return true
}

// forward returns the score and hidden activations for x.
func (hn *HeadNet) forward(x []float64) (float64, []float64) {
	s := 0.0
	for j, v := range x {
		s += hn.Lin[j] * v
	}
	h := make([]float64, Hidden)
	for i := 0; i < Hidden; i++ {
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
func (hn *HeadNet) probs(opts [][]float64) ([]float64, [][]float64) {
	scores := make([]float64, len(opts))
	hidden := make([][]float64, len(opts))
	mx := math.Inf(-1)
	for i, x := range opts {
		scores[i], hidden[i] = hn.forward(x)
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

// Step is one recorded decision.
type Step struct {
	Head    policy.Head
	Options [][]float64
	Chosen  int
}

// Sampler plays one seat with a (frozen) network and records its decisions.
// It implements policy.Learner.
type Sampler struct {
	Net   *Net
	Rng   *rand.Rand
	Steps []Step
	// Greedy takes the most likely option instead of sampling (evaluation).
	Greedy bool
}

// Pick implements policy.Learner.
func (s *Sampler) Pick(h policy.Head, opts [][]float64) int {
	if len(opts) == 0 {
		return -1
	}
	hn := s.Net.Heads[h]
	p, _ := hn.probs(opts)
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
	if len(opts) > 1 { // single-option "decisions" teach nothing
		s.Steps = append(s.Steps, Step{Head: h, Options: opts, Chosen: i})
	}
	return i
}
