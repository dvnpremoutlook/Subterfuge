package arena

import (
	"context"
	"math"
	"sync"

	"tidebound/engine"
	"tidebound/learner"
)

// Lineup is every agent's networks at one moment, for Benchmark.
type Lineup struct{ n nets }

// LineupOf builds a lineup from each agent's tactics and diplomacy networks
// (an agent missing from either map plays untrained networks there).
func LineupOf(tac, dip map[string]*learner.Net) Lineup {
	out := nets{}
	fresh := freshAll()
	for _, a := range AgentNames() {
		p := fresh[a]
		if n := tac[a]; n != nil {
			p.tac = n
		}
		if n := dip[a]; n != nil {
			p.dip = n
		}
		out[a] = p
	}
	return Lineup{out}
}

// LineupFrom is the agents' current networks.
func LineupFrom(brains map[string]*Brains) Lineup { return Lineup{snapshotAll(brains)} }

// FreshLineup is untrained networks for every agent.
func FreshLineup() Lineup { return Lineup{freshAll()} }

// BenchResult compares two lineups over paired games.
type BenchResult struct {
	Games  int `json:"games"`
	WinsA  int `json:"wins_a"`
	WinsB  int `json:"wins_b"`
	NoWins int `json:"no_winner"`
	// Share is A's share of the decided games, with a 95% interval that
	// treats each pair of games as one sample (the two games of a pair share
	// a map, so they aren't independent).
	Share   float64 `json:"share"`
	ShareLo float64 `json:"share_lo"`
	ShareHi float64 `json:"share_hi"`
	// Place is the mean training reward (finishing place, +1..-1) of each
	// side's seats; Diff is A's minus B's per pair of games, with a 95%
	// interval over the pairs.
	PlaceA float64 `json:"place_a"`
	PlaceB float64 `json:"place_b"`
	Diff   float64 `json:"diff"`
	DiffLo float64 `json:"diff_lo"`
	DiffHi float64 `json:"diff_hi"`
	OreA   float64 `json:"ore_a"`
	OreB   float64 `json:"ore_b"`
	Hours  float64 `json:"hours"`
}

// Benchmark plays pairs of games between lineups a and b: in each pair both
// games use the same map and seed, and the two lineups swap seats, so luck of
// the map and seat cancels out. Both play their best choices (greedy), with
// no reputations, so the comparison stays fixed however training goes.
func Benchmark(ctx context.Context, a, b Lineup, pairs int, seed int64, parallel int, cfg *engine.Config) BenchResult {
	sp := &SelfPlay{Parallel: parallel, Cfg: cfg}
	sp.defaults()
	type pairOut struct {
		ok                     bool
		winsA, winsB, none     int
		rewA, rewB, oreA, oreB float64
		nA, nB                 float64
		hours                  float64
	}
	res := make([]pairOut, pairs)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(sp.Parallel, max(1, pairs)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				var po pairOut
				for flip := 0; flip < 2; flip++ {
					kinds := make([]int, Agents)
					for s := range kinds {
						if (s+flip)%2 == 1 {
							kinds[s] = seatStart // lineup b
						}
					}
					p := sp.play(kinds, a.n, b.n, nil, nil, profiles{}, seed*7919+int64(i), true)
					r := p.g.Result // a finished game always has one
					rewards := PlacementRewards(p.g)
					po.hours += r.Hours
					switch {
					case r.Winner < 0:
						po.none++
					case kinds[r.Winner] == seatCurrent:
						po.winsA++
					default:
						po.winsB++
					}
					for s, k := range kinds {
						if k == seatCurrent {
							po.rewA, po.oreA, po.nA = po.rewA+rewards[s], po.oreA+r.Ore[s], po.nA+1
						} else {
							po.rewB, po.oreB, po.nB = po.rewB+rewards[s], po.oreB+r.Ore[s], po.nB+1
						}
					}
				}
				po.ok = true
				res[i] = po
			}
		}()
	}
	for i := 0; i < pairs && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var out BenchResult
	var diffs []float64
	var pairWins, pairDecided []float64
	var rewA, rewB, oreA, oreB, nA, nB, hours float64
	for _, po := range res {
		if !po.ok {
			continue
		}
		out.Games += 2
		out.WinsA += po.winsA
		out.WinsB += po.winsB
		out.NoWins += po.none
		rewA, rewB, oreA, oreB, nA, nB = rewA+po.rewA, rewB+po.rewB, oreA+po.oreA, oreB+po.oreB, nA+po.nA, nB+po.nB
		hours += po.hours
		diffs = append(diffs, po.rewA/po.nA-po.rewB/po.nB)
		pairWins, pairDecided = append(pairWins, float64(po.winsA)), append(pairDecided, float64(po.winsA+po.winsB))
	}
	if out.Games == 0 {
		return out
	}
	out.Share, out.ShareLo, out.ShareHi = clusteredShare(pairWins, pairDecided)
	out.PlaceA, out.PlaceB = rewA/nA, rewB/nB
	out.OreA, out.OreB = oreA/nA, oreB/nB
	out.Hours = hours / float64(out.Games)
	mean, sd := 0.0, 0.0
	for _, d := range diffs {
		mean += d / float64(len(diffs))
	}
	for _, d := range diffs {
		sd += (d - mean) * (d - mean)
	}
	if len(diffs) > 1 {
		sd = math.Sqrt(sd / float64(len(diffs)-1))
	}
	half := 1.96 * sd / math.Sqrt(float64(len(diffs)))
	out.Diff, out.DiffLo, out.DiffHi = mean, mean-half, mean+half
	return out
}

// clusteredShare is the share Σwins/Σdecided over pairs of games with a 95%
// interval from the between-pair variance of a ratio estimate (each pair is
// one sample). With fewer than 2 informative pairs it falls back to Wilson.
func clusteredShare(wins, decided []float64) (p, lo, hi float64) {
	var W, N float64
	k := 0
	for i := range wins {
		W, N = W+wins[i], N+decided[i]
		if decided[i] > 0 {
			k++
		}
	}
	if k < 2 || N == 0 {
		return wilson(int(W), int(N))
	}
	p = W / N
	ss := 0.0
	for i := range wins {
		d := wins[i] - p*decided[i]
		ss += d * d
	}
	se := math.Sqrt(float64(k) / float64(k-1) * ss / (N * N))
	return p, math.Max(0, p-1.96*se), math.Min(1, p+1.96*se)
}

// wilson is the share k/n with its 95% Wilson score interval.
func wilson(k, n int) (p, lo, hi float64) {
	if n == 0 {
		return 0.5, 0, 1
	}
	const z = 1.96
	p = float64(k) / float64(n)
	nn := float64(n)
	c := (p + z*z/(2*nn)) / (1 + z*z/nn)
	h := z * math.Sqrt(p*(1-p)/nn+z*z/(4*nn*nn)) / (1 + z*z/nn)
	return p, c - h, c + h
}

// Into makes l every agent's live networks (each as its trainer's next
// version; the optimizers restart).
func (l Lineup) Into(brains map[string]*Brains) {
	for a, b := range brains {
		if p, ok := l.n[a]; ok {
			b.Tactics.Restore(p.tac)
			b.Diplomacy.Restore(p.dip)
		}
	}
}
