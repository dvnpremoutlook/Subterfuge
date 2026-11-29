package policy

import (
	"math/rand"
	"reflect"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
)

func play(first engine.Bot, seed int64) *engine.Result {
	seats := []engine.Bot{first, bots.NewGreedy(), bots.NewAggro(), bots.NewMiner(), bots.NewRandom()}
	return engine.New(seats, seed, nil, nil).Run()
}

// The default genome must play exactly like the greedy bot, so swapping the
// policy in changes nothing until it is tuned.
func TestDefaultGenomeIsGreedy(t *testing.T) {
	for seed := int64(1); seed <= 8; seed++ {
		want := play(bots.NewGreedy(), seed)
		got := play(New(DefaultGenome()), seed)
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("seed %d: policy %+v, greedy %+v", seed, got, want)
		}
	}
}

func TestAlliesAreNotAttacked(t *testing.T) {
	g := DefaultGenome()
	g.Aggression = 1
	for seed := int64(1); seed <= 4; seed++ {
		p := New(g)
		p.SetIntents(Intents{Allies: map[int]bool{1: true}})
		seats := []engine.Bot{p, bots.NewPassive()}
		game := engine.New(seats, seed, nil, nil)
		game.Run()
		for _, e := range game.Events {
			if e["type"] == "combat" && e["attacker"] == 0 && e["defender"] == 1 {
				t.Fatalf("seed %d: attacked an ally at t=%v", seed, e["t"])
			}
		}
	}
}

func TestNoiseVariesPlay(t *testing.T) {
	g := DefaultGenome()
	g.Noise = 0.8
	a, b := 0, 0
	for seed := int64(1); seed <= 6; seed++ {
		ra := play(New(g), seed)
		rb := play(New(DefaultGenome()), seed)
		if !reflect.DeepEqual(ra, rb) {
			a++
		}
		b++
	}
	if a == 0 {
		t.Fatalf("noise 0.8 never changed a game out of %d", b)
	}
}

func TestArchive(t *testing.T) {
	var a Archive
	if !a.Offer(&Elite{Cell: [2]int{1, 1}, Fitness: 0.3, Genome: DefaultGenome()}) {
		t.Fatal("empty cell refused")
	}
	if a.Offer(&Elite{Cell: [2]int{1, 1}, Fitness: 0.2, Genome: DefaultGenome()}) {
		t.Fatal("worse elite accepted")
	}
	hot := DefaultGenome()
	hot.Aggression = 1
	a.Offer(&Elite{Cell: [2]int{4, 2}, Desc: [2]float64{0.9, 0.5}, Fitness: 0.25, Genome: hot})
	if got := a.Pick("aggressive", rand.New(rand.NewSource(1))); got.Aggression != 1 {
		t.Fatalf("aggressive stance picked %+v", got)
	}
	if a.Best().Fitness != 0.3 {
		t.Fatal("best")
	}
	if CellOf([2]float64{1, 0}) != [2]int{Bins - 1, 0} {
		t.Fatal("cell clamp")
	}
}

// A chooser that always takes the heuristic's first candidate behaves like
// a narrower greedy bot and must finish games; noop-only must never attack.
func TestChooser(t *testing.T) {
	first := New(DefaultGenome())
	n := 0
	first.Chooser = func(_ *engine.Observation, c []Candidate) int {
		n++
		for _, x := range c {
			if len(x.Features) != NumFeatures {
				t.Fatalf("features %d", len(x.Features))
			}
		}
		if c[len(c)-1].Port != -1 {
			t.Fatal("last candidate must be no-op")
		}
		return 0
	}
	if r := play(first, 3); r == nil || n == 0 {
		t.Fatal("chooser never called")
	}
	idle := New(DefaultGenome())
	idle.Chooser = func(_ *engine.Observation, c []Candidate) int { return len(c) - 1 }
	play(idle, 3)
	if idle.Stats.PlayerAttacks+idle.Stats.DormantAttacks != 0 {
		t.Fatal("no-op chooser attacked")
	}
	if len(FeatureNames) != NumFeatures {
		t.Fatal("feature names out of date")
	}
}
