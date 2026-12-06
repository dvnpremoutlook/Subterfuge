package learner

import (
	"fmt"
	"math"
	"math/rand"
)

// ResidualHidden is the residual critic's hidden width.
const ResidualHidden = 64

// ResidualSeed seeds every residual critic's hidden layer. It is the same for
// every agent, family and experiment seed, so each treatment arm starts from
// identical critic weights.
const ResidualSeed = 20525

// Residual is the residual state critic, the treatment of the critic
// experiment (docs/CRITIC.md). One per network, so one per agent and model
// family, shared by all of the family's heads:
//
//	V(step) = Values[head](mean option, state) + Residual(step)
//	Residual(step) = OutB[head] + Out[head]·tanh(W·x + B)
//	x = Spec.Critic features as recorded, one-hot head, ln(options)/3
//
// Its hidden layer starts at fixed nonzero weights and its readouts at zero,
// so a fresh residual adds exactly 0: the same value estimates, advantages and
// policy updates as the existing critic until it has learned something. It
// learns only through the value loss of the combined estimate. No policy
// head reads it, and the advantages it contributes to are fixed before each
// update, as for the existing critic.
type Residual struct {
	In   int         `json:"in"`
	W    [][]float64 `json:"w"`     // [ResidualHidden][In]
	B    []float64   `json:"b"`     // [ResidualHidden]
	Out  [][]float64 `json:"out"`   // [heads][ResidualHidden]
	OutB []float64   `json:"out_b"` // [heads]
}

// residualIn is the input width of spec's residual critic.
func (s Spec) residualIn() int { return len(s.Critic) + len(s.Heads) + 1 }

// NewResidual is a fresh residual critic for spec: deterministic hidden
// weights, zero readouts (it estimates 0 until trained).
func NewResidual(spec Spec) *Residual {
	rng := rand.New(rand.NewSource(ResidualSeed))
	in := spec.residualIn()
	r := &Residual{In: in, B: make([]float64, ResidualHidden), OutB: make([]float64, len(spec.Heads))}
	for i := 0; i < ResidualHidden; i++ {
		row := make([]float64, in)
		for j := range row {
			row[j] = rng.NormFloat64() / math.Sqrt(float64(in))
		}
		r.W = append(r.W, row)
	}
	for range spec.Heads {
		r.Out = append(r.Out, make([]float64, ResidualHidden))
	}
	return r
}

// fits reports whether r has spec's shape.
func (r *Residual) fits(spec Spec) error {
	if r.In != spec.residualIn() || len(r.W) != ResidualHidden || len(r.B) != ResidualHidden ||
		len(r.Out) != len(spec.Heads) || len(r.OutB) != len(spec.Heads) {
		return fmt.Errorf("%s: residual critic is malformed", spec.Model)
	}
	vals := append(append([]float64(nil), r.B...), r.OutB...)
	for _, row := range r.W {
		if len(row) != r.In {
			return fmt.Errorf("%s: residual critic is malformed", spec.Model)
		}
		vals = append(vals, row...)
	}
	for _, row := range r.Out {
		if len(row) != ResidualHidden {
			return fmt.Errorf("%s: residual critic is malformed", spec.Model)
		}
		vals = append(vals, row...)
	}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%s: residual critic has a non-finite weight", spec.Model)
		}
	}
	return nil
}

// residualInput is a decision's residual-critic input: the critic features as
// recorded (zeros where a step recorded fewer), its head one-hot, and the
// size of its option set. Nothing depends on the option chosen.
func residualInput(st Step, spec Spec) []float64 {
	nc := len(spec.Critic)
	x := make([]float64, spec.residualIn())
	copy(x[:nc], st.State)
	x[nc+st.Head] = 1
	x[len(x)-1] = math.Log(float64(max(1, len(st.Options)))) / 3
	return x
}

// forward is the residual estimate for head h, and its hidden activations.
func (r *Residual) forward(h int, x []float64) (float64, []float64) {
	hid := make([]float64, ResidualHidden)
	v := r.OutB[h]
	for i := 0; i < ResidualHidden; i++ {
		z := r.B[i]
		for j, xv := range x {
			z += r.W[i][j] * xv
		}
		hid[i] = math.Tanh(z)
		v += r.Out[h][i] * hid[i]
	}
	return v, hid
}

// Estimate is the residual critic's estimate for one decision (tests, tools).
func (r *Residual) Estimate(spec Spec, st Step) float64 {
	v, _ := r.forward(st.Head, residualInput(st, spec))
	return v
}

// resGrad mirrors a Residual's parameters.
type resGrad struct {
	w    [][]float64
	b    []float64
	out  [][]float64
	outB []float64
}

func zeroRes(r *Residual) *resGrad {
	g := &resGrad{b: make([]float64, ResidualHidden), outB: make([]float64, len(r.OutB))}
	for range r.W {
		g.w = append(g.w, make([]float64, r.In))
	}
	for range r.Out {
		g.out = append(g.out, make([]float64, ResidualHidden))
	}
	return g
}

// add accumulates c · d estimate(h, x) / d params.
func (g *resGrad) add(r *Residual, h int, x, hid []float64, c float64) {
	g.outB[h] += c
	for i := 0; i < ResidualHidden; i++ {
		g.out[h][i] += c * hid[i]
		d := c * r.Out[h][i] * (1 - hid[i]*hid[i])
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

func (g *resGrad) addAll(o *resGrad) {
	for i := range g.w {
		for j := range g.w[i] {
			g.w[i][j] += o.w[i][j]
		}
		g.b[i] += o.b[i]
	}
	for h := range g.out {
		for i := range g.out[h] {
			g.out[h][i] += o.out[h][i]
		}
		g.outB[h] += o.outB[h]
	}
}

// flat and resParams use the same order: w rows, b, out rows, outB.
func (g *resGrad) flat() []float64 {
	var f []float64
	for _, r := range g.w {
		f = append(f, r...)
	}
	f = append(f, g.b...)
	for _, r := range g.out {
		f = append(f, r...)
	}
	return append(f, g.outB...)
}

func resParams(r *Residual) []*float64 {
	var ps []*float64
	add := func(xs []float64) {
		for i := range xs {
			ps = append(ps, &xs[i])
		}
	}
	for _, row := range r.W {
		add(row)
	}
	add(r.B)
	for _, row := range r.Out {
		add(row)
	}
	add(r.OutB)
	return ps
}

// SetResidual gives the live network a fresh residual critic (on) or removes
// it (off), and restarts the residual's optimizer. The policy heads and the
// existing value heads are untouched.
func (t *Trainer) SetResidual(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.net.Res = nil
	if on {
		t.net.Res = NewResidual(t.Spec)
	}
	t.rm, t.rv, t.rt = nil, nil, 0
}
