package arena

import (
	"context"
	"fmt"
	"math"
	"sync"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
	"tidebound/policy"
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
	// behaviour of each side: pacts it broke per game, share of its seats
	// alive at the end; pacts signed per game overall
	BetrayA float64 `json:"betray_a"`
	BetrayB float64 `json:"betray_b"`
	AliveA  float64 `json:"alive_a"`
	AliveB  float64 `json:"alive_b"`
	Pacts   float64 `json:"pacts"`
	// attack behaviour per seat and game, and what any re-ranking did
	SideA SideStats         `json:"side_a"`
	SideB SideStats         `json:"side_b"`
	RankA *policy.RankStats `json:"rank_a,omitempty"`
	RankB *policy.RankStats `json:"rank_b,omitempty"`
	Pairs int               `json:"pairs_completed"`
}

// BenchOptions change how a side plays in a benchmark, for diagnosis: a
// fixed persona hint for every agent (instead of none: benchmarks have no
// reputations, so agents are "forming" and get the strategist's hint), and
// heads that play their hint instead of the network (HintHeads).
type BenchOptions struct {
	PersonaA, PersonaB string
	HintsA, HintsB     map[int]map[int]int
	// NoReserveA/B: that side never offers attacks that commit the reserve
	// (as before tactics revision 4), to measure what reserve attacks are
	// worth with the same networks.
	NoReserveA, NoReserveB bool
	// AttackHintA/B, when set, multiply that side's attack-head hint input
	// (the "heuristic" feature) by this factor before its networks score
	// the options (1 = unchanged, 0 = the hint unseen), for diagnosis.
	AttackHintA, AttackHintB *float64
	// AttackRankA/B, when set, re-rank that side's attacks (the network
	// still decides whether to attack; see policy.AttackRanker).
	AttackRankA, AttackRankB *AttackRank
}

// AttackRank is a re-ranking of a side's attacks: a mode of policy.RankModes
// and, for "probe", the frozen probe.
type AttackRank struct {
	Mode  string
	Probe *policy.AttackProbe
}

// Check refuses a re-ranking that can't run as asked.
func (r *AttackRank) Check() error {
	ok := false
	for _, m := range policy.RankModes {
		ok = ok || m == r.Mode
	}
	if !ok {
		return fmt.Errorf("attack rank mode %q: one of %v", r.Mode, policy.RankModes)
	}
	if r.Mode == policy.RankProbe {
		if r.Probe == nil {
			return fmt.Errorf("attack rank %q needs a probe", r.Mode)
		}
		return r.Probe.Check()
	}
	return nil
}

// attachRanker gives an agent seat's policy a ranker, fed the attack head's
// probabilities by the learner's probe hook.
func attachRanker(a *diplomat.Agent, r *AttackRank) {
	p, ok := a.Tactics.(*policy.Policy)
	if !ok {
		return
	}
	s, ok := p.Learner.(*learner.Sampler)
	if !ok {
		return
	}
	rk := &policy.AttackRanker{Mode: r.Mode, Probe: r.Probe}
	prev := s.Probe
	s.Probe = func(h int, opts [][]float64, pr []float64, chosen int) {
		if h == int(policy.HeadAttack) {
			rk.P = pr
		}
		if prev != nil {
			prev(h, opts, pr, chosen)
		}
	}
	p.Rank = rk
}

// SideStats are a side's attack behaviour, per seat and game.
type SideStats struct {
	Attacks        float64 `json:"attacks"`
	PlayerAttacks  float64 `json:"player_attacks"`
	DormantAttacks float64 `json:"dormant_attacks"`
	ReserveAttacks float64 `json:"reserve_attacks"`
	PackageAttacks float64 `json:"package_attacks"`
	SpecsLaunched  float64 `json:"specs_launched"`
}

func (s *SideStats) add(st policy.Stats) {
	s.Attacks += float64(st.Attacks)
	s.PlayerAttacks += float64(st.PlayerAttacks)
	s.DormantAttacks += float64(st.DormantAttacks)
	s.ReserveAttacks += float64(st.ReserveAttacks)
	s.PackageAttacks += float64(st.PackageAttacks)
	s.SpecsLaunched += float64(st.SpecsLaunched)
}

func (s *SideStats) scale(n float64) {
	if n > 0 {
		s.Attacks, s.PlayerAttacks, s.DormantAttacks = s.Attacks/n, s.PlayerAttacks/n, s.DormantAttacks/n
		s.ReserveAttacks, s.PackageAttacks, s.SpecsLaunched = s.ReserveAttacks/n, s.PackageAttacks/n, s.SpecsLaunched/n
	}
}

// SetAttackHint makes an agent seat's attack head see its hint input
// multiplied by f (1 leaves it exactly as it was).
func SetAttackHint(a *diplomat.Agent, f float64) {
	if p, ok := a.Tactics.(*policy.Policy); ok {
		if s, ok := p.Learner.(*learner.Sampler); ok {
			if f == 1 {
				delete(s.Scale, int(policy.HeadAttack))
				return
			}
			if s.Scale == nil {
				s.Scale = map[int]learner.FeatureScale{}
			}
			s.Scale[int(policy.HeadAttack)] = learner.FeatureScale{Feature: policy.FeatHint, By: f}
		}
	}
}

// Benchmark plays pairs of games between lineups a and b: in each pair both
// games use the same map and seed, and the two lineups swap seats, so luck of
// the map and seat cancels out. Both play their best choices (greedy), with
// no reputations, so the comparison stays fixed however training goes.
func Benchmark(ctx context.Context, a, b Lineup, pairs int, seed int64, parallel int, cfg *engine.Config, opts ...BenchOptions) BenchResult {
	sp := &SelfPlay{Parallel: parallel, Cfg: cfg, persona: map[int]string{}, hints: map[int]map[int]map[int]int{}, noRes: map[int]bool{}, atkHint: map[int]float64{},
		rank: map[int]*AttackRank{}}
	sp.defaults()
	for _, o := range opts {
		if o.PersonaA != "" {
			sp.persona[seatCurrent] = o.PersonaA
		}
		if o.PersonaB != "" {
			sp.persona[seatStart] = o.PersonaB
		}
		if o.HintsA != nil {
			sp.hints[seatCurrent] = o.HintsA
		}
		if o.HintsB != nil {
			sp.hints[seatStart] = o.HintsB
		}
		if o.AttackHintA != nil {
			sp.atkHint[seatCurrent] = *o.AttackHintA
		}
		if o.AttackHintB != nil {
			sp.atkHint[seatStart] = *o.AttackHintB
		}
		sp.noRes[seatCurrent] = sp.noRes[seatCurrent] || o.NoReserveA
		sp.noRes[seatStart] = sp.noRes[seatStart] || o.NoReserveB
		if o.AttackRankA != nil {
			sp.rank[seatCurrent] = o.AttackRankA
		}
		if o.AttackRankB != nil {
			sp.rank[seatStart] = o.AttackRankB
		}
	}
	type pairOut struct {
		sideA, sideB           SideStats
		rankA, rankB           policy.RankStats
		ok                     bool
		winsA, winsB, none     int
		rewA, rewB, oreA, oreB float64
		nA, nB                 float64
		hours                  float64
		brA, brB, alA, alB     float64
		pacts                  float64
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
						if ag, ok := p.seats[s].(*diplomat.Agent); ok {
							if pol, ok := ag.Tactics.(*policy.Policy); ok {
								side, rk := &po.sideB, &po.rankB
								if k == seatCurrent {
									side, rk = &po.sideA, &po.rankA
								}
								side.add(pol.Stats)
								if pol.Rank != nil {
									rk.Merge(pol.Rank.Stats)
								}
							}
						}
						al := 0.0
						if r.Alive[s] {
							al = 1
						}
						if k == seatCurrent {
							po.rewA, po.oreA, po.nA, po.alA = po.rewA+rewards[s], po.oreA+r.Ore[s], po.nA+1, po.alA+al
						} else {
							po.rewB, po.oreB, po.nB, po.alB = po.rewB+rewards[s], po.oreB+r.Ore[s], po.nB+1, po.alB+al
						}
					}
					for _, pk := range p.g.Pacts {
						if pk.Status == engine.PactActive || pk.Status == engine.PactEnded || pk.Status == engine.PactBroken {
							po.pacts++
						}
						if pk.Status == engine.PactBroken {
							if kinds[pk.BrokenBy] == seatCurrent {
								po.brA++
							} else {
								po.brB++
							}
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
	var rewA, rewB, oreA, oreB, nA, nB, hours, brA, brB, alA, alB, pacts float64
	var rankA, rankB policy.RankStats
	for _, po := range res {
		if !po.ok {
			continue
		}
		out.Pairs++
		out.Games += 2
		for _, x := range []struct {
			dst *SideStats
			src SideStats
		}{{&out.SideA, po.sideA}, {&out.SideB, po.sideB}} {
			x.dst.Attacks += x.src.Attacks
			x.dst.PlayerAttacks += x.src.PlayerAttacks
			x.dst.DormantAttacks += x.src.DormantAttacks
			x.dst.ReserveAttacks += x.src.ReserveAttacks
			x.dst.PackageAttacks += x.src.PackageAttacks
			x.dst.SpecsLaunched += x.src.SpecsLaunched
		}
		rankA.Merge(po.rankA)
		rankB.Merge(po.rankB)
		out.WinsA += po.winsA
		out.WinsB += po.winsB
		out.NoWins += po.none
		rewA, rewB, oreA, oreB, nA, nB = rewA+po.rewA, rewB+po.rewB, oreA+po.oreA, oreB+po.oreB, nA+po.nA, nB+po.nB
		hours += po.hours
		brA, brB, alA, alB, pacts = brA+po.brA, brB+po.brB, alA+po.alA, alB+po.alB, pacts+po.pacts
		diffs = append(diffs, po.rewA/po.nA-po.rewB/po.nB)
		pairWins, pairDecided = append(pairWins, float64(po.winsA)), append(pairDecided, float64(po.winsA+po.winsB))
	}
	if out.Games == 0 {
		return out
	}
	out.Share, out.ShareLo, out.ShareHi = clusteredShare(pairWins, pairDecided)
	out.SideA.scale(nA)
	out.SideB.scale(nB)
	if sp.rank[seatCurrent] != nil {
		out.RankA = &rankA
	}
	if sp.rank[seatStart] != nil {
		out.RankB = &rankB
	}
	out.PlaceA, out.PlaceB = rewA/nA, rewB/nB
	out.OreA, out.OreB = oreA/nA, oreB/nB
	out.Hours = hours / float64(out.Games)
	g := float64(out.Games)
	out.BetrayA, out.BetrayB, out.Pacts = brA/g, brB/g, pacts/g
	out.AliveA, out.AliveB = alA/nA, alB/nB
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

// setHints makes the named heads of an agent's networks play their hint (the
// hand-written choice) instead of the network: h[0] tactics, h[1] diplomacy,
// head index → index of its "heuristic" feature.
func setHints(a *diplomat.Agent, h map[int]map[int]int) {
	if p, ok := a.Tactics.(*policy.Policy); ok {
		if s, ok := p.Learner.(*learner.Sampler); ok && h[0] != nil {
			s.Hint = h[0]
		}
	}
	if nb := netBrain(a); nb != nil {
		if s, ok := nb.Net.(*learner.Sampler); ok && h[1] != nil {
			s.Hint = h[1]
		}
	}
}

// HintHeads maps head names ("escort", "place", "stance", …) to the heads
// of each model that should play their hint, for BenchOptions.
func HintHeads(names []string) (map[int]map[int]int, error) {
	out := map[int]map[int]int{}
	for _, name := range names {
		found := false
		for m, spec := range []learner.Spec{learner.TacticsSpec(), diplomat.DiplomacySpec()} {
			for h, hd := range spec.Heads {
				if hd.Name != name {
					continue
				}
				for j, f := range hd.Features {
					if f == "heuristic" {
						if out[m] == nil {
							out[m] = map[int]int{}
						}
						out[m][h] = j
						found = true
					}
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("no head %q", name)
		}
	}
	return out, nil
}

// AttackDiagnosis plays games with every seat on lineup l, choosing as in
// training (temperature 1) but learning nothing, and reports how the attack
// heads spread their probability ("att_*", see policy.AttackDiag), with
// the raw tallies and the number of seat-games. hint, when set, multiplies
// every seat's attack-head hint input. Read-only.
func AttackDiagnosis(ctx context.Context, l Lineup, games int, seed int64, parallel int, cfg *engine.Config, hint *float64) (map[string]float64, policy.AttackDiag, float64) {
	sp := &SelfPlay{Parallel: parallel, Cfg: cfg, atkHint: map[int]float64{}}
	sp.defaults()
	if hint != nil {
		sp.atkHint[seatCurrent] = *hint
	}
	kinds := make([]int, Agents) // every seat current
	res := make([]played, games)
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < max(1, parallel); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				res[i] = sp.play(kinds, l.n, l.n, l.n, nil, profiles{}, seed*1_000_003+int64(i), false)
				for _, s := range res[i].seats { // keep memory flat: steps aren't needed
					if a, ok := s.(*diplomat.Agent); ok {
						if p := TacticsOf(a); p != nil {
							if smp, ok := p.Learner.(*learner.Sampler); ok {
								smp.Steps = nil
							}
						}
					}
				}
			}
		}()
	}
	for i := 0; i < games && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var d policy.AttackDiag
	n := 0.0
	for _, p := range res {
		d.Merge(p.diag)
		n += p.diagN
	}
	out := map[string]float64{"games": float64(games)}
	d.Metrics(out, "att_", n)
	return out, d, n
}
