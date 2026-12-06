package policy

import (
	"math"
	"strings"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
)

// The critic features start with StateOf exactly, stay finite and bounded
// through real games, use only the observation, and the pick index is set
// per decision.
func TestCriticStateOf(t *testing.T) {
	seats := []engine.Bot{bots.NewGreedy(), bots.NewAggro(), bots.NewMiner(), bots.NewGreedy(), bots.NewAggro()}
	g := engine.New(seats, 3, nil, nil)
	cfg := engine.DefaultConfig()
	seen := make([]float64, len(CriticNames))
	for i := 0; i < 4000 && g.Result == nil; i++ {
		g.Step()
		if i%50 != 0 {
			continue
		}
		for p := range seats {
			obs := g.Observe(p)
			x := CriticStateOf(obs, cfg.MaxHours, cfg.VictoryOre, cfg.RigPayoutH)
			if len(x) != len(CriticNames) {
				t.Fatalf("%d features, want %d", len(x), len(CriticNames))
			}
			base := StateOf(obs, cfg.MaxHours, cfg.VictoryOre)
			for j, v := range base {
				if x[j] != v {
					t.Fatalf("feature %s: %v, StateOf %v", CriticNames[j], x[j], v)
				}
			}
			for j, v := range x {
				if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 20 {
					t.Fatalf("feature %s = %v", CriticNames[j], v)
				}
				seen[j] = math.Max(seen[j], v)
			}
			if x[len(x)-1] != 0 {
				t.Fatal("pick index set before a pick")
			}
		}
	}
	for j, name := range CriticExtraNames {
		if seen[len(StateNames)+j] == 0 && !strings.HasPrefix(name, "e_spec") && name != "e_captives_held/10" { // scripted bots seldom move specialists
			t.Errorf("extra feature %s never nonzero over a game", name)
		}
	}
	x := WithPick(CriticStateOf(nil, 300, 200, 0), 3)
	if x[len(x)-1] != 3.0/8 || WithPick(x, 20)[len(x)-1] != 1 {
		t.Fatal("pick index")
	}
}
