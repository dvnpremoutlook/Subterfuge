package policy

// Forcing one attack decision (the strategic continuation pilot; nil in play
// and training). The policy counts its attack-head decisions (picks with at
// least two options); at decision At it takes option Option instead of the
// network's choice, once, and the rest of the pipeline (escort, sizing,
// launch, later picks) runs as usual. Observe, when set, sees every
// decision, for choosing which to force.

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
)

// ForceDecision is one attack decision as played.
type ForceDecision struct {
	N        int         // this policy's attack decisions before it
	Pick     int         // pick within the check-in (0 = first)
	Hour     float64     // game time
	Options  [][]float64 // features, as the network saw them (before any diagnostic scaling)
	P        []float64   // the network's probabilities (nil if not known)
	Baseline int         // the network's choice
	Hash     string      // fingerprint of the options
}

// AttackForce forces one attack decision; see the top of this file.
type AttackForce struct {
	At      int    // decision to force (-1: never)
	Option  int    // the option to take there
	Hash    string // when set, the options there must fingerprint to this, or nothing is forced
	Observe func(ForceDecision)
	// P must hold the attack head's probabilities for the current decision
	// (set by the learner's probe hook) for Observe to see them.
	P []float64

	// results
	Count    int     // decisions seen
	Fired    bool    // the force happened
	Mismatch string  // the decision at At wasn't the one expected (nothing forced)
	Baseline int     // the network's choice at At
	FiredH   float64 // when
	Launched int     // after firing: 1 the forced attack launched, 0 it was refused, -1 hold or not reached
	firing   bool
}

// OptionsHash fingerprints a decision's options.
func OptionsHash(opts [][]float64) string {
	h := sha256.New()
	var b [8]byte
	for _, x := range opts {
		binary.LittleEndian.PutUint64(b[:], uint64(len(x)))
		h.Write(b[:])
		for _, v := range x {
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
			h.Write(b[:])
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// decide is called with the network's choice at every attack decision.
func (f *AttackForce) decide(opts [][]float64, baseline, pick int, hour float64) int {
	n := f.Count
	f.Count++
	f.firing = false
	if f.Observe != nil {
		var p []float64
		if len(f.P) == len(opts) {
			p = append([]float64(nil), f.P...)
		}
		f.Observe(ForceDecision{N: n, Pick: pick, Hour: hour, Options: opts, P: p, Baseline: baseline, Hash: OptionsHash(opts)})
	}
	if n != f.At || f.Fired {
		return baseline
	}
	if f.Hash != "" && OptionsHash(opts) != f.Hash {
		f.Mismatch = "options differ from the recorded decision"
		return baseline
	}
	if f.Option < 0 || f.Option >= len(opts) {
		f.Mismatch = "option out of range"
		return baseline
	}
	f.Fired, f.Baseline, f.FiredH, f.Launched = true, baseline, hour, -1
	f.firing = opts[f.Option][FeatNoop] == 0
	return f.Option
}

// launched records whether the forced attack launched.
func (f *AttackForce) launched(ok bool) {
	if f.firing {
		f.firing = false
		f.Launched = 0
		if ok {
			f.Launched = 1
		}
	}
}
