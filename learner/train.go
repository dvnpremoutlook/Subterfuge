package learner

import (
	"math"
	"runtime"
	"sync"
)

// Config tunes training.
type Config struct {
	LR      float64 // Adam learning rate (default 1e-2)
	Entropy float64 // exploration bonus (default 0.01), only below the floor
	// EntropyFloor: the bonus applies only to decisions whose entropy is
	// below this share of the maximum, ln(options) (default 0.6). A constant
	// bonus wins against a noisy reward signal and drifts choices to
	// uniform; the floor only stops them from becoming too certain.
	EntropyFloor float64
	ClipNorm     float64 // gradient norm clip (default 1)
	Epochs       int     // PPO passes over each batch (default 3)
	Clip         float64 // PPO ratio clip (default 0.2)
}

func (c Config) withDefaults() Config {
	if c.LR <= 0 {
		c.LR = 3e-3
	}
	if c.Entropy <= 0 {
		c.Entropy = 0.01
	}
	if c.ClipNorm <= 0 {
		c.ClipNorm = 1
	}
	if c.Epochs <= 0 {
		c.Epochs = 3
	}
	if c.Clip <= 0 {
		c.Clip = 0.2
	}
	if c.EntropyFloor <= 0 {
		c.EntropyFloor = 0.6
	}
	return c
}

// Trainer owns one model's live network and updates it. Safe for concurrent
// use: games take snapshots and report back.
type Trainer struct {
	Cfg  Config
	Spec Spec

	mu   sync.Mutex
	net  *Net
	m, v []float64 // Adam moments over the flattened parameters
	t    int
}

// NewTrainer wraps a network (nil or incompatible = a fresh one for spec).
func NewTrainer(spec Spec, n *Net, cfg Config) *Trainer {
	if n != nil && !n.Compatible(spec) {
		if up, ok := spec.Upgrade(n, 1); ok { // an earlier revision: keep what it learned
			n = up
		}
	}
	if n == nil || !n.Compatible(spec) {
		old := n
		n = New(spec, 1)
		if old != nil && old.Model == spec.Model { // features changed: restart, keep versions increasing
			n.Version = old.Version
		}
	}
	n.Model = spec.Model
	return &Trainer{Cfg: cfg.withDefaults(), Spec: spec, net: n}
}

// Restore replaces the live network with a copy of n (an earlier version of
// this model) as the next version; the optimizer restarts.
func (t *Trainer) Restore(n *Net) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := n.Clone()
	c.Model, c.Version = t.Spec.Model, t.net.Version+1 // a new version, so the restored weights are the latest
	t.net, t.m, t.v, t.t = c, nil, nil, 0
}

// Snapshot returns a copy of the current network for one game.
func (t *Trainer) Snapshot() *Net {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.net.Clone()
}

// Seat is one learning seat's decisions and final reward in a game.
type Seat struct {
	Steps  []Step
	Reward float64
}

// Game is the learning seats of one game plus every seat's reward (learning
// or not), which sets the baseline the learners are judged against.
type Game struct {
	Seats   []Seat
	Rewards []float64 // all seats; nil = the learning seats' rewards
}

// Metrics summarise one update.
type Metrics struct {
	Model     string             `json:"model"`
	Version   int                `json:"version"`
	Games     int                `json:"games"` // trained on so far
	Batch     int                `json:"batch"` // games in this update
	Seats     int                `json:"seats"`
	Steps     map[string]int     `json:"steps"`     // decisions per head
	Entropy   map[string]float64 `json:"entropy"`   // mean policy entropy per head
	Heuristic map[string]float64 `json:"heuristic"` // share of choices matching the reference
	Choice    map[string][]int   `json:"choice"`    // how often each option index was chosen (diplomacy)
	RewardStd float64            `json:"reward_std"`
	GradNorm  float64            `json:"grad_norm"`
	KL        float64            `json:"kl"`         // mean KL(old || new) after the update
	ValueLoss float64            `json:"value_loss"` // weighted squared error of the value estimates
	ClipFrac  float64            `json:"clip_frac"`  // share of steps whose ratio hit the clip
	// AdvStd is the spread of the advantages this update learned from;
	// ExplainedVar is the share of the outcomes' variance the value heads
	// predicted before the update (1 = perfect, 0 = no better than the mean).
	AdvStd       float64            `json:"adv_std"`
	ExplainedVar float64            `json:"explained_var"`
	Rewards      []float64          `json:"rewards,omitempty"`
	Eval         map[string]float64 `json:"eval,omitempty"` // set by the self-play loop
}

type sample struct {
	st Step
	z  float64 // its seat's reward against its game's table, in standard deviations
	w  float64 // 1 / steps of its seat / seats in batch
	// adv is z minus the value head's estimate before this update, fixed for
	// all its epochs (PPO's advantages don't move while the critic learns)
	adv float64
}

// Learn updates the network from a batch of finished games (PPO with a
// value baseline). Each learning seat's result is its reward against all
// seats of its game, in standard deviations (z). Each of its decisions is
// credited with z minus the value estimate for that decision's situation,
// and pushed toward (or away from) the choice it made by that much, averaged
// per seat so long games don't dominate, with the probability ratio to the
// playing network clipped for stability. The value heads learn to predict z.
// The gradient work runs on every CPU core.
func (t *Trainer) Learn(games []Game) (Metrics, *Net) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.net
	met := Metrics{Model: t.Spec.Model, Batch: len(games), Steps: map[string]int{}, Entropy: map[string]float64{},
		Heuristic: map[string]float64{}, Choice: map[string][]int{}}
	var samples []sample
	var allStd []float64
	seats := 0
	for _, g := range games {
		rs := g.Rewards
		if rs == nil {
			for _, s := range g.Seats {
				rs = append(rs, s.Reward)
			}
		}
		mean, sd := meanStd(rs)
		allStd = append(allStd, sd)
		for _, s := range g.Seats {
			if len(s.Steps) == 0 {
				continue
			}
			seats++
			met.Rewards = append(met.Rewards, s.Reward)
			z := 0.0
			if sd > 1e-6 {
				z = math.Max(-3, math.Min(3, (s.Reward-mean)/sd))
			}
			for _, st := range s.Steps {
				samples = append(samples, sample{st: st, z: z, w: 1 / float64(len(s.Steps))})
			}
		}
	}
	met.Seats = seats
	if len(allStd) > 0 {
		met.RewardStd, _ = meanStd(allStd)
	}
	if seats == 0 {
		return met, n.Clone()
	}
	for i := range samples {
		samples[i].w /= float64(seats)
	}
	heur := t.heuristicIdx()
	for _, s := range samples { // statistics of the batch as played
		name := t.Spec.Heads[s.st.Head].Name
		met.Steps[name]++
		if k := heur[s.st.Head]; k >= 0 && s.st.Options[s.st.Chosen][k] > 0 {
			met.Heuristic[name]++
		}
		c := met.Choice[name]
		for len(c) <= s.st.Chosen {
			c = append(c, 0)
		}
		c[s.st.Chosen]++
		met.Choice[name] = c
	}
	for name, k := range met.Steps {
		met.Heuristic[name] /= float64(k)
	}
	H := len(n.Heads)
	var advs, zs, errs []float64
	for i := range samples {
		s := &samples[i]
		v, _ := n.Values[s.st.Head].forward(valueInput(s.st.Options, s.st.State, len(t.Spec.State)))
		s.adv = math.Max(-3, math.Min(3, s.z-v))
		advs, zs, errs = append(advs, s.adv), append(zs, s.z), append(errs, s.z-v)
	}
	if len(samples) > 1 {
		_, met.AdvStd = meanStd(advs)
		_, zsd := meanStd(zs)
		_, esd := meanStd(errs)
		if zsd > 0 {
			met.ExplainedVar = 1 - esd*esd/(zsd*zsd)
		}
	}
	for epoch := 0; epoch < t.Cfg.Epochs; epoch++ {
		type part struct {
			g       []*grad
			clipped int
			ent     map[string]float64
			vloss   float64
		}
		workers := min(runtime.NumCPU(), max(1, len(samples)/64))
		parts := make([]part, workers)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				pt := part{g: zeroLike(n), ent: map[string]float64{}}
				for i := w; i < len(samples); i += workers {
					s := samples[i]
					h := s.st.Head
					hn, g := n.Heads[h], pt.g[h]
					p, hid := hn.probs(s.st.Options)
					ent := 0.0
					for _, q := range p {
						if q > 0 {
							ent -= q * math.Log(q)
						}
					}
					pt.ent[t.Spec.Heads[h].Name] += ent
					floor := t.Cfg.EntropyFloor * math.Log(float64(len(s.st.Options)))
					// value baseline (the estimate is not differentiated through the policy term)
					vn := n.Values[h]
					mo := valueInput(s.st.Options, s.st.State, len(t.Spec.State))
					v, vh := vn.forward(mo)
					adv := s.adv
					pt.vloss += (s.z - v) * (s.z - v) * s.w
					pt.g[H+h].add(vn, mo, vh, 0.5*(s.z-v)*s.w) // ascent on -½(z−v)²
					ratio := p[s.st.Chosen] / math.Max(1e-8, s.st.P)
					active := !((adv > 0 && ratio > 1+t.Cfg.Clip) || (adv < 0 && ratio < 1-t.Cfg.Clip))
					if !active {
						pt.clipped++
					}
					for j, x := range s.st.Options {
						c := 0.0
						if active { // d (ratio·A) / d score_j = ratio·A·(1[j=a] − p_j)
							c = -p[j]
							if j == s.st.Chosen {
								c += 1
							}
							c *= ratio * adv
						}
						if p[j] > 0 && ent < floor {
							c += t.Cfg.Entropy * -p[j] * (math.Log(p[j]) + ent)
						}
						c *= s.w
						if c != 0 {
							g.add(hn, x, hid[j], c)
						}
					}
				}
				parts[w] = pt
			}(w)
		}
		wg.Wait()
		grads := parts[0].g
		clipped, vloss := 0, 0.0
		entSum := map[string]float64{}
		for i, pt := range parts {
			if i > 0 {
				for h := range grads {
					grads[h].addAll(pt.g[h])
				}
			}
			clipped += pt.clipped
			vloss += pt.vloss
			for k, v := range pt.ent {
				entSum[k] += v
			}
		}
		if epoch == 0 {
			for name, k := range met.Steps {
				met.Entropy[name] = entSum[name] / float64(k)
			}
			met.ValueLoss = vloss
		}
		met.ClipFrac = float64(clipped) / float64(len(samples))
		flat := flatten(grads)
		norm := 0.0
		for _, v := range flat {
			norm += v * v
		}
		norm = math.Sqrt(norm)
		if epoch == 0 {
			met.GradNorm = norm
		}
		if norm > t.Cfg.ClipNorm {
			for i := range flat {
				flat[i] *= t.Cfg.ClipNorm / norm
			}
		}
		if norm > 0 {
			t.adam(flat)
		}
	}
	// how far the update moved the policy on this batch
	kl := 0.0
	for _, s := range samples {
		p, _ := n.Heads[s.st.Head].probs(s.st.Options)
		kl += math.Log(math.Max(1e-8, s.st.P) / math.Max(1e-8, p[s.st.Chosen]))
	}
	met.KL = kl / float64(len(samples))
	n.Games += len(games)
	n.Version++
	met.Version, met.Games = n.Version, n.Games
	return met, n.Clone()
}

func (t *Trainer) heuristicIdx() []int {
	out := make([]int, len(t.Spec.Heads))
	for h, hd := range t.Spec.Heads {
		out[h] = -1
		for j, name := range hd.Features {
			if name == "heuristic" {
				out[h] = j
			}
		}
	}
	return out
}

// adam applies one ascent step (g holds gradients of the objective).
func (t *Trainer) adam(g []float64) {
	params := paramPtrs(t.net)
	if len(t.m) != len(params) {
		t.m, t.v, t.t = make([]float64, len(params)), make([]float64, len(params)), 0
	}
	t.t++
	const b1, b2, eps = 0.9, 0.999, 1e-8
	c1, c2 := 1-math.Pow(b1, float64(t.t)), 1-math.Pow(b2, float64(t.t))
	for i, p := range params {
		t.m[i] = b1*t.m[i] + (1-b1)*g[i]
		t.v[i] = b2*t.v[i] + (1-b2)*g[i]*g[i]
		*p += t.Cfg.LR * (t.m[i] / c1) / (math.Sqrt(t.v[i]/c2) + eps)
	}
}

// grad mirrors a HeadNet's parameters.
type grad struct {
	lin []float64
	w   [][]float64
	b   []float64
	out []float64
}

// add accumulates c · d score(x) / d params.
func (g *grad) add(hn *HeadNet, x, hid []float64, c float64) {
	for j, v := range x {
		g.lin[j] += c * v
	}
	for i := 0; i < Hidden; i++ {
		g.out[i] += c * hid[i]
		d := c * hn.Out[i] * (1 - hid[i]*hid[i])
		if d == 0 {
			continue
		}
		g.b[i] += d
		row := g.w[i]
		for j, v := range x {
			row[j] += d * v
		}
	}
}

// addAll adds another gradient of the same head.
func (g *grad) addAll(o *grad) {
	for j := range g.lin {
		g.lin[j] += o.lin[j]
	}
	for i := range g.w {
		for j := range g.w[i] {
			g.w[i][j] += o.w[i][j]
		}
	}
	for i := range g.b {
		g.b[i] += o.b[i]
		g.out[i] += o.out[i]
	}
}

// zeroLike makes empty gradients for every head: policy heads, then values.
func zeroLike(n *Net) []*grad {
	var out []*grad
	for _, hn := range n.all() {
		g := &grad{lin: make([]float64, hn.In), b: make([]float64, Hidden), out: make([]float64, Hidden)}
		for i := 0; i < Hidden; i++ {
			g.w = append(g.w, make([]float64, hn.In))
		}
		out = append(out, g)
	}
	return out
}

// flatten and paramPtrs use the same order: per head lin, w rows, b, out.
func flatten(gs []*grad) []float64 {
	var f []float64
	for _, g := range gs {
		f = append(f, g.lin...)
		for _, r := range g.w {
			f = append(f, r...)
		}
		f = append(f, g.b...)
		f = append(f, g.out...)
	}
	return f
}

func paramPtrs(n *Net) []*float64 {
	var ps []*float64
	add := func(xs []float64) {
		for i := range xs {
			ps = append(ps, &xs[i])
		}
	}
	for _, hn := range n.all() {
		add(hn.Lin)
		for _, r := range hn.W {
			add(r)
		}
		add(hn.B)
		add(hn.Out)
	}
	return ps
}

func meanStd(xs []float64) (float64, float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	m := 0.0
	for _, x := range xs {
		m += x
	}
	m /= float64(len(xs))
	v := 0.0
	for _, x := range xs {
		v += (x - m) * (x - m)
	}
	return m, math.Sqrt(v / float64(len(xs)))
}
