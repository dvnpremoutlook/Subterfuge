package arena

import (
	"math"
	"sort"

	"tidebound/engine"
)

// PlaceRewards is the training reward by finishing place in a 10-player
// game, 1st to 10th. It sums to zero: the top three gain, the bottom three
// lose, and the middle changes a little with each place.
var PlaceRewards = []float64{1, 0.6, 0.4, 0.2, 0.1, -0.1, -0.2, -0.4, -0.6, -1}

// Places ranks every seat of a finished game (1 = best):
//
//   - the winner is 1st;
//   - then the players still alive, by ore (how close they came to winning:
//     the game's own measure, which also decides a game that runs out of
//     time), ports breaking ties;
//   - then the eliminated players, those knocked out later ahead of earlier.
//
// The reward is the fixed place table, never ore itself. (Ranking survivors
// by ports alone taught agents to hoard ports and stop collecting ore, so
// they stopped winning.)
//
// Seats level on all of that share a place (the best one of their group);
// PlacementRewards gives them the average reward of the places they cover.
func Places(g *engine.Game) []int {
	order, key := rankOrder(g)
	places := make([]int, len(order))
	for i, s := range order {
		if i > 0 && key(s) == key(order[i-1]) {
			places[s] = places[order[i-1]]
		} else {
			places[s] = i + 1
		}
	}
	return places
}

// rankOrder sorts seats best first and returns a key that is equal for
// seats level with each other.
func rankOrder(g *engine.Game) ([]int, func(int) [3]float64) {
	r := g.Result
	key := func(s int) [3]float64 {
		switch {
		case r != nil && r.Winner == s:
			return [3]float64{2, 0, 0}
		case g.Players[s].Alive:
			ore, ports := 0.0, 0.0
			if r != nil && s < len(r.Ports) && s < len(r.Ore) {
				ore, ports = r.Ore[s], float64(r.Ports[s])
			}
			return [3]float64{1, ore, ports}
		default:
			return [3]float64{0, 0, g.Players[s].EliminatedAt}
		}
	}
	order := make([]int, len(g.Players))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ka, kb := key(order[a]), key(order[b])
		for i := range ka {
			if ka[i] != kb[i] {
				return ka[i] > kb[i]
			}
		}
		return false
	})
	return order, key
}

// PlaceReward is the reward for place (1-based, 1 = best) out of n players:
// PlaceRewards stretched to n places, so 1st is always +1 and last -1.
func PlaceReward(place, n int) float64 {
	if n <= 1 {
		return 0
	}
	f := float64(place-1) / float64(n-1) * float64(len(PlaceRewards)-1)
	i := int(math.Floor(f))
	if i >= len(PlaceRewards)-1 {
		return PlaceRewards[len(PlaceRewards)-1]
	}
	w := f - float64(i)
	return PlaceRewards[i]*(1-w) + PlaceRewards[i+1]*w
}

// PlacementRewards is every seat's training reward from its place; seats
// level with each other share the average reward of the places they cover.
func PlacementRewards(g *engine.Game) []float64 {
	n := len(g.Players)
	order, key := rankOrder(g)
	out := make([]float64, n)
	for i := 0; i < n; {
		j := i
		for j+1 < n && key(order[j+1]) == key(order[i]) {
			j++
		}
		sum := 0.0
		for p := i; p <= j; p++ {
			sum += PlaceReward(p+1, n)
		}
		for p := i; p <= j; p++ {
			out[order[p]] = sum / float64(j-i+1)
		}
		i = j + 1
	}
	return out
}
