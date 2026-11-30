package arena

import (
	"math"
	"testing"

	"tidebound/engine"
)

func fakeGame(winner int, alive []bool, ports []int, elimAt []float64) *engine.Game {
	g := &engine.Game{Result: &engine.Result{Winner: winner, Ports: ports, Alive: alive}}
	for i := range alive {
		g.Players = append(g.Players, &engine.Player{ID: i, Alive: alive[i], EliminatedAt: elimAt[i]})
	}
	return g
}

func TestPlaceRewardTable(t *testing.T) {
	sum := 0.0
	for p := 1; p <= 10; p++ {
		sum += PlaceReward(p, 10)
	}
	if PlaceReward(1, 10) != 1 || PlaceReward(2, 10) != 0.6 || PlaceReward(10, 10) != -1 || math.Abs(sum) > 1e-9 {
		t.Fatalf("10-player table wrong (sum %v)", sum)
	}
	if PlaceReward(1, 4) != 1 || PlaceReward(4, 4) != -1 || PlaceReward(1, 2) != 1 || PlaceReward(2, 2) != -1 {
		t.Fatal("smaller games should still run from +1 to -1")
	}
}

func TestPlacesIgnoreOre(t *testing.T) {
	// seat 2 wins; seats 0, 3 alive with 5 and 2 ports; seat 1 died at 50h, seat 4 at 10h
	g := fakeGame(2, []bool{true, false, true, true, false}, []int{5, 0, 9, 2, 0}, []float64{0, 50, 0, 0, 10})
	g.Result.Ore = []float64{0, 999, 0, 999, 999} // must not matter
	want := []int{2, 4, 1, 3, 5}
	for s, p := range Places(g) {
		if p != want[s] {
			t.Fatalf("places %v, want %v", Places(g), want)
		}
	}
	r := PlacementRewards(g)
	if r[2] != 1 || r[4] != -1 || !(r[0] > r[3] && r[3] > r[1]) {
		t.Fatalf("rewards %v", r)
	}
}

func TestLevelSeatsShareReward(t *testing.T) {
	// no winner, two survivors with equal ports: they share 1st and 2nd
	g := fakeGame(-1, []bool{true, true, false}, []int{4, 4, 0}, []float64{0, 0, 30})
	r := PlacementRewards(g)
	if r[0] != r[1] || math.Abs(r[0]-(PlaceReward(1, 3)+PlaceReward(2, 3))/2) > 1e-9 || r[2] != -1 {
		t.Fatalf("rewards %v", r)
	}
	if p := Places(g); p[0] != 1 || p[1] != 1 || p[2] != 3 {
		t.Fatalf("places %v", p)
	}
}
