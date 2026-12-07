package learner

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
)

// WidenSeed seeds the new hidden units of a widened policy head
// (WidenActor), apart from every gameplay and training stream. Each model and
// head gets its own stream: WidenSeed + fnv64(model) + head.
const WidenSeed = 64064

// WidenActor widens every policy head of n to width hidden units without
// changing what it computes (the capacity experiment, docs/CAPACITY.md):
//
//	lin, W[:old], B[:old], Out[:old]  kept exactly
//	W[old:]  deterministic N(0, 1/inputs), each row its own draw
//	B[old:]  0 (as in New)
//	Out[old:] 0
//
// so every score is old + 0 and the policy plays exactly as before. The new
// output weights get gradient at once (their activations are nonzero), the
// new input weights once those have moved. The value heads keep Hidden
// units. It returns a hash of the new units' initial weights.
func (n *Net) WidenActor(width int) (string, error) {
	old := n.ActorWidth()
	if width < old {
		return "", fmt.Errorf("%s: can't narrow the policy heads from %d to %d units", n.Model, old, width)
	}
	f := fnv.New64a()
	f.Write([]byte(n.Model))
	h := sha256.New()
	for hd, hn := range n.Heads {
		rng := rand.New(rand.NewSource(WidenSeed + int64(f.Sum64()&0x7fffffff) + int64(hd)))
		for i := old; i < width; i++ {
			row := make([]float64, hn.In)
			for j := range row {
				row[j] = rng.NormFloat64() / math.Sqrt(float64(hn.In))
				binary.Write(h, binary.LittleEndian, row[j])
			}
			hn.W = append(hn.W, row)
			hn.B = append(hn.B, 0)
			hn.Out = append(hn.Out, 0)
		}
	}
	n.Width = width
	if width == Hidden {
		n.Width = 0
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// Widen widens the live network's policy heads (WidenActor) and restarts
// the optimizer (the experiment arms start with fresh moments anyway).
func (t *Trainer) Widen(width int) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	hash, err := t.net.WidenActor(width)
	if err == nil {
		t.m, t.v, t.t = nil, nil, 0
	}
	return hash, err
}

// Capacity is per-update telemetry of a widened network's units beyond
// Hidden ("new") against the original ones ("old"). Read-only: it is
// computed after the update from the weights and up to capacitySamples of
// the batch's decisions, uses no random stream and changes nothing.
type Capacity struct {
	OldUpdate   float64 `json:"old_update"`    // L2 norm of this update's change to the old policy parameters (lin and old units)
	NewUpdate   float64 `json:"new_update"`    // ... to the new units (W, B and Out)
	NewInUpdate float64 `json:"new_in_update"` // ... to the new units' input weights and biases only
	NewOutNorm  float64 `json:"new_out_norm"`  // L2 norm of the new units' output weights
	OldRMS      float64 `json:"old_rms"`       // RMS over options of the old units' hidden contribution to the score
	NewRMS      float64 `json:"new_rms"`       // ... of the new units'
	Corr        float64 `json:"corr"`          // correlation of the two contributions over options
	AblationKL  float64 `json:"ablation_kl"`   // mean KL(policy || policy without the new units) per decision
	NewActVar   float64 `json:"new_act_var"`   // mean variance of a new unit's activation over options
	NewSat      float64 `json:"new_saturated"` // share of new activations with |tanh| > 0.95
	// AblationKLByHead is AblationKL per head.
	AblationKLByHead map[string]float64 `json:"ablation_kl_by_head,omitempty"`
}

const capacitySamples = 256

// policyParams lists the policy heads' parameters as (old, new, newIn)
// slices of pointers, splitting units at Hidden.
func policyParams(n *Net) (old, nu, nuIn []*float64) {
	for _, hn := range n.Heads {
		for j := range hn.Lin {
			old = append(old, &hn.Lin[j])
		}
		for i := range hn.B {
			ps := []*float64{&hn.B[i], &hn.Out[i]}
			for j := range hn.W[i] {
				ps = append(ps, &hn.W[i][j])
			}
			if i < Hidden {
				old = append(old, ps...)
				continue
			}
			nu = append(nu, ps...)
			nuIn = append(nuIn, &hn.B[i])
			for j := range hn.W[i] {
				nuIn = append(nuIn, &hn.W[i][j])
			}
		}
	}
	return
}

func values(ps []*float64) []float64 {
	out := make([]float64, len(ps))
	for i, p := range ps {
		out[i] = *p
	}
	return out
}

func distance(a []float64, ps []*float64) float64 {
	s := 0.0
	for i, p := range ps {
		d := *p - a[i]
		s += d * d
	}
	return math.Sqrt(s)
}

// capacityStats measures a widened network after an update; before holds
// values(policyParams(n)) from before it.
func capacityStats(n *Net, spec Spec, samples []sample, before [3][]float64) *Capacity {
	old, nu, nuIn := policyParams(n)
	c := &Capacity{OldUpdate: distance(before[0], old), NewUpdate: distance(before[1], nu), NewInUpdate: distance(before[2], nuIn),
		AblationKLByHead: map[string]float64{}}
	for _, hn := range n.Heads {
		for _, o := range hn.Out[Hidden:] {
			c.NewOutNorm += o * o
		}
	}
	c.NewOutNorm = math.Sqrt(c.NewOutNorm)
	step := max(1, len(samples)/capacitySamples)
	var olds, news []float64
	var actSum, actSq []float64
	nAct, sat := 0, 0
	headKL, headN := map[string]float64{}, map[string]float64{}
	decisions := 0
	for k := 0; k < len(samples); k += step {
		st := samples[k].st
		hn := n.Heads[st.Head]
		w := len(hn.B)
		if actSum == nil || len(actSum) < w-Hidden {
			actSum, actSq = make([]float64, w-Hidden), make([]float64, w-Hidden)
		}
		full, abl := make([]float64, len(st.Options)), make([]float64, len(st.Options))
		for oi, x := range st.Options {
			s, hid := hn.forward(x)
			nc := 0.0
			for i := Hidden; i < w; i++ {
				nc += hn.Out[i] * hid[i]
				actSum[i-Hidden] += hid[i]
				actSq[i-Hidden] += hid[i] * hid[i]
				if math.Abs(hid[i]) > 0.95 {
					sat++
				}
			}
			lin := 0.0
			for j, v := range x {
				lin += hn.Lin[j] * v
			}
			olds, news = append(olds, s-lin-nc), append(news, nc)
			full[oi], abl[oi] = s, s-nc
			nAct++
		}
		kl := klSoftmax(full, abl)
		name := spec.Heads[st.Head].Name
		c.AblationKL += kl
		headKL[name] += kl
		headN[name]++
		decisions++
	}
	if decisions == 0 {
		return c
	}
	c.AblationKL /= float64(decisions)
	for name, v := range headKL {
		c.AblationKLByHead[name] = v / headN[name]
	}
	c.OldRMS, c.NewRMS = rms(olds), rms(news)
	c.Corr = corr(olds, news)
	for i := range actSum {
		m := actSum[i] / float64(nAct)
		c.NewActVar += (actSq[i]/float64(nAct) - m*m) / float64(len(actSum))
	}
	c.NewSat = float64(sat) / float64(nAct*max(1, len(actSum)))
	return c
}

// klSoftmax is KL(softmax(a) || softmax(b)).
func klSoftmax(a, b []float64) float64 {
	pa, pb := softmax(a), softmax(b)
	kl := 0.0
	for i := range pa {
		if pa[i] > 0 {
			kl += pa[i] * math.Log(pa[i]/math.Max(1e-300, pb[i]))
		}
	}
	return kl
}

func softmax(s []float64) []float64 {
	mx := math.Inf(-1)
	for _, v := range s {
		mx = math.Max(mx, v)
	}
	out, sum := make([]float64, len(s)), 0.0
	for i, v := range s {
		out[i] = math.Exp(v - mx)
		sum += out[i]
	}
	for i := range out {
		out[i] /= sum
	}
	return out
}

func rms(xs []float64) float64 {
	s := 0.0
	for _, x := range xs {
		s += x * x
	}
	return math.Sqrt(s / float64(max(1, len(xs))))
}

func corr(a, b []float64) float64 {
	ma, sa := meanStd(a)
	mb, sb := meanStd(b)
	if sa == 0 || sb == 0 {
		return 0
	}
	c := 0.0
	for i := range a {
		c += (a[i] - ma) * (b[i] - mb)
	}
	return c / float64(len(a)) / (sa * sb)
}
