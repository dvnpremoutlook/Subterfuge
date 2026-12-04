package arena

import (
	"testing"

	"tidebound/engine"
	"tidebound/policy"
)

type obsDec struct {
	seat int
	d    policy.ForceDecision
}

func cvCfg() *engine.Config {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 120
	return cfg
}

// Replaying a source game with a forced no-op reproduces it exactly; the
// force fires once, at the recorded decision; a different option changes
// the game; replicate seeds vary it; branches are independent and repeat.
func TestContinuationFidelity(t *testing.T) {
	l, cfg := FreshLineup(), cvCfg()
	const seed = 4242
	var decs []obsDec
	src := PlaySource(l, cfg, seed, func(s int, d policy.ForceDecision) { decs = append(decs, obsDec{s, d}) })
	again := PlaySource(l, cfg, seed, nil)
	if src[0].EndHash != again[0].EndHash {
		t.Fatal("source game not deterministic (or observing changed it)")
	}
	if src[0].Agents != len(AgentNames()) {
		t.Fatalf("%d of %d seats are agents", src[0].Agents, len(AgentNames()))
	}
	// a mid-game attack decision with an alternative
	var pick *obsDec
	for i := range decs {
		d := decs[i].d
		if d.Hour > 30 && len(d.Options) >= 3 && d.P != nil {
			pick = &decs[i]
			break
		}
	}
	if pick == nil {
		t.Fatal("no decision to branch")
	}
	d := pick.d
	alt := 0
	if alt == d.Baseline {
		alt = 1
	}
	br := CVBranch{Seed: seed, Actor: pick.seat, At: d.N, Option: d.Baseline, Hash: d.Hash, NoReseed: true}
	noop := PlayBranch(l, cfg, br)
	if !noop.Fired || noop.Mismatch != "" || noop.Baseline != d.Baseline || noop.ForcedH != d.Hour {
		t.Fatalf("no-op branch: %+v", noop)
	}
	if noop.EndHash != src[pick.seat].EndHash || noop.Reward != src[pick.seat].Reward {
		t.Fatalf("forced no-op diverged from the source game: %s vs %s", noop.EndHash, src[pick.seat].EndHash)
	}
	br.Option = alt
	forced := PlayBranch(l, cfg, br)
	if !forced.Fired || forced.EndHash == src[pick.seat].EndHash {
		t.Fatalf("forcing option %d (baseline %d) changed nothing: %+v", alt, d.Baseline, forced)
	}
	if PlayBranch(l, cfg, br) != forced {
		t.Fatal("branch not repeatable")
	}
	// replicate seeds: matched within a seed, different across seeds
	br.Option, br.NoReseed = d.Baseline, false
	ends := map[string]bool{}
	for r := int64(0); r < 4; r++ {
		br.RepSeed = 100 + r
		o := PlayBranch(l, cfg, br)
		if !o.Fired {
			t.Fatal("not fired")
		}
		ends[o.EndHash] = true
	}
	if len(ends) < 2 {
		t.Fatal("replicates don't vary")
	}
	// a stale fingerprint forces nothing
	br.Hash = "0000"
	if o := PlayBranch(l, cfg, br); o.Fired || o.Mismatch == "" {
		t.Fatalf("stale decision forced: %+v", o)
	}
	// unreachable decision
	br.Hash, br.At = d.Hash, 1<<30
	if o := PlayBranch(l, cfg, br); o.Fired || o.Mismatch == "" {
		t.Fatalf("unreached decision: %+v", o)
	}
}
