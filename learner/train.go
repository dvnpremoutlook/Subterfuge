package learner

import (
	"math"
	"sync"

	"tidebound/policy"
)

// Config tunes training.
type Config struct {
	LR       float64 // Adam learning rate (default 3e-3)
	Entropy  float64 // entropy bonus (default 0.01)
	ClipNorm float64 // gradient norm clip (default 1)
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
	return c
}

// Trainer owns the live network and updates it after each game. Safe for
// concurrent use: games take snapshots and report back.
type Trainer struct {
	Cfg Config

	mu   sync.Mutex
	net  *Net
	m, v []float64 // Adam moments over the flattened parameters
	t    int
}

// NewTrainer wraps a network (nil = a fresh one).
func NewTrainer(n *Net, cfg Config) *Trainer {
	if n == nil || !n.Compatible() {
		old := n
		n = New(1)
		if old != nil { // features changed: restart, but keep version numbers increasing
			n.Version = old.Version
		}
	}
	return &Trainer{Cfg: cfg.withDefaults(), net: n}
}

// Snapshot returns a copy of the current network for one game.
func (t *Trainer) Snapshot() *Net {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.net.Clone()
}

// Seat is one seat's decisions and final reward in a game.
type Seat struct {
	Steps  []Step
	Reward float64
}

// Metrics summarise one update.
type Metrics struct {
	Version   int                `json:"version"`
	Games     int                `json:"games"`
	Seats     int                `json:"seats"`
	Steps     map[string]int     `json:"steps"`      // decisions per head
	Entropy   map[string]float64 `json:"entropy"`    // mean policy entropy per head
	Heuristic map[string]float64 `json:"heuristic"`  // share of choices matching the heuristic
	RewardStd float64            `json:"reward_std"` // spread of rewards across seats
	GradNorm  float64            `json:"grad_norm"`  // before clipping
	BestSeat  int                `json:"best_seat"`  // highest reward this game
	Rewards   []float64          `json:"rewards"`    // per seat
}

// Learn updates the network from one finished game where every seat played
// the same snapshot (self-play). Each seat's advantage is its reward against
// the other seats' mean, in standard deviations; every decision of that seat
// is pushed toward (or away from) the choice it made, weighted by the
// advantage and averaged per seat so long games do not dominate.
func (t *Trainer) Learn(seats []Seat) (Metrics, *Net) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.net
	met := Metrics{Steps: map[string]int{}, Entropy: map[string]float64{}, Heuristic: map[string]float64{}, BestSeat: -1}
	rs := make([]float64, len(seats))
	for i, s := range seats {
		rs[i] = s.Reward
		if met.BestSeat < 0 || s.Reward > rs[met.BestSeat] {
			met.BestSeat = i
		}
	}
	met.Rewards = rs
	mean, sd := meanStd(rs)
	met.RewardStd = sd
	grads := zeroLike(n)
	heurIdx := make([]int, len(n.Heads))
	for h := range n.Heads {
		heurIdx[h] = -1
		for j, name := range policy.FeatureNamesOf(policy.Head(h)) {
			if name == "heuristic" {
				heurIdx[h] = j
			}
		}
	}
	for _, s := range seats {
		if len(s.Steps) == 0 {
			continue
		}
		met.Seats++
		adv := 0.0
		if sd > 1e-6 {
			adv = math.Max(-3, math.Min(3, (s.Reward-mean)/sd))
		}
		w := 1 / float64(len(s.Steps))
		for _, st := range s.Steps {
			hn, g := n.Heads[st.Head], grads[st.Head]
			name := policy.HeadNames[st.Head]
			p, hid := hn.probs(st.Options)
			ent := 0.0
			for _, q := range p {
				if q > 0 {
					ent -= q * math.Log(q)
				}
			}
			met.Steps[name]++
			met.Entropy[name] += ent
			if k := heurIdx[st.Head]; k >= 0 && st.Options[st.Chosen][k] > 0 {
				met.Heuristic[name]++
			}
			for j, x := range st.Options {
				c := -p[j] // d log p(chosen) / d score_j
				if j == st.Chosen {
					c += 1
				}
				c *= adv
				if p[j] > 0 { // d entropy / d score_j
					c += t.Cfg.Entropy * -p[j] * (math.Log(p[j]) + ent)
				}
				c *= w
				if c == 0 {
					continue
				}
				g.add(hn, x, hid[j], c)
			}
		}
	}
	for h, name := range policy.HeadNames {
		if k := met.Steps[name]; k > 0 {
			met.Entropy[name] /= float64(k)
			met.Heuristic[name] /= float64(k)
		}
		_ = h
	}
	scale := 1 / math.Max(1, float64(met.Seats))
	flat := flatten(grads)
	norm := 0.0
	for i := range flat {
		flat[i] *= scale
		norm += flat[i] * flat[i]
	}
	norm = math.Sqrt(norm)
	met.GradNorm = norm
	if norm > t.Cfg.ClipNorm {
		for i := range flat {
			flat[i] *= t.Cfg.ClipNorm / norm
		}
	}
	if met.Seats > 0 && norm > 0 {
		t.adam(flat)
	}
	n.Games++
	n.Version++
	met.Version, met.Games = n.Version, n.Games
	return met, n.Clone()
}

// adam applies one ascent step (flat holds gradients of the objective).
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

func zeroLike(n *Net) []*grad {
	var out []*grad
	for _, hn := range n.Heads {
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
	for _, hn := range n.Heads {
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
