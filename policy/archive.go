package policy

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"

	"tidebound/bots"
	"tidebound/engine"
)

// Quality-diversity (MAP-Elites): the archive keeps the best genome found in
// each cell of a behaviour grid instead of one overall winner. The axes are
// how much a genome fights players (vs. expanding into dormant ports) and how
// early it builds its first rig. A tuned population therefore covers
// rushers, turtles and miners, and agents can switch style mid-game.

// Bins is the grid size per axis.
const Bins = 5

// Elite is the best genome found for one behaviour cell.
type Elite struct {
	Cell    [2]int     `json:"cell"`
	Desc    [2]float64 `json:"desc"` // measured behaviour, 0..1 per axis
	Fitness float64    `json:"fitness"`
	Games   int        `json:"games"`
	Genome  Genome     `json:"genome"`
}

// Archive is a MAP-Elites grid.
type Archive struct {
	Elites []*Elite `json:"elites"` // sorted by cell
	Evals  int      `json:"evals"`
}

// Describe maps behaviour stats to descriptor values in 0..1.
func Describe(s Stats) [2]float64 {
	fight := float64(s.PlayerAttacks) / float64(s.PlayerAttacks+s.DormantAttacks+1)
	rig := 1.0
	if s.FirstRigH >= 0 {
		rig = math.Min(1, s.FirstRigH/240)
	}
	return [2]float64{fight, rig}
}

// CellOf bins a descriptor.
func CellOf(d [2]float64) [2]int {
	var c [2]int
	for i, v := range d {
		c[i] = min(Bins-1, max(0, int(v*Bins)))
	}
	return c
}

// Get returns the elite in a cell or nil.
func (a *Archive) Get(c [2]int) *Elite {
	for _, e := range a.Elites {
		if e.Cell == c {
			return e
		}
	}
	return nil
}

// Offer inserts e if its cell is empty or e is fitter. Reports insertion.
func (a *Archive) Offer(e *Elite) bool {
	if old := a.Get(e.Cell); old != nil {
		if e.Fitness <= old.Fitness {
			return false
		}
		*old = *e
		return true
	}
	a.Elites = append(a.Elites, e)
	sort.Slice(a.Elites, func(i, j int) bool {
		ci, cj := a.Elites[i].Cell, a.Elites[j].Cell
		return ci[0] < cj[0] || (ci[0] == cj[0] && ci[1] < cj[1])
	})
	return true
}

// Best returns the fittest elite or nil.
func (a *Archive) Best() *Elite {
	var best *Elite
	for _, e := range a.Elites {
		if best == nil || e.Fitness > best.Fitness {
			best = e
		}
	}
	return best
}

// Stances names styles an agent can ask for.
var Stances = []string{"balanced", "aggressive", "economic", "defensive", "wild"}

// Pick resolves a stance to a genome. Unknown stances and an empty archive
// fall back to the best elite or DefaultGenome.
func (a *Archive) Pick(stance string, rng *rand.Rand) Genome {
	if a == nil || len(a.Elites) == 0 {
		return DefaultGenome()
	}
	score := func(e *Elite) float64 { return e.Fitness }
	switch stance {
	case "aggressive":
		score = func(e *Elite) float64 { return e.Fitness + e.Desc[0] }
	case "economic":
		score = func(e *Elite) float64 { return e.Fitness + (1 - e.Desc[1]) }
	case "defensive":
		score = func(e *Elite) float64 { return e.Fitness + (1 - e.Desc[0]) }
	case "wild":
		return a.Sample(rng).Genome.Clone()
	}
	var best *Elite
	for _, e := range a.Elites {
		if best == nil || score(e) > score(best) {
			best = e
		}
	}
	return best.Genome.Clone()
}

// Sample draws an elite, weighted toward fitter ones but giving every cell a
// chance (this is what keeps play varied from game to game).
func (a *Archive) Sample(rng *rand.Rand) *Elite {
	tot := 0.0
	for _, e := range a.Elites {
		tot += 0.05 + math.Max(0, e.Fitness)
	}
	r := rng.Float64() * tot
	for _, e := range a.Elites {
		r -= 0.05 + math.Max(0, e.Fitness)
		if r <= 0 {
			return e
		}
	}
	return a.Elites[len(a.Elites)-1]
}

// Load reads an archive file.
func Load(path string) (*Archive, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var a Archive
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, e := range a.Elites {
		if e.Genome.HireWeights == nil {
			e.Genome.HireWeights = map[string]float64{}
		}
	}
	return &a, nil
}

// Save writes the archive as indented JSON.
func (a *Archive) Save(path string) error {
	b, err := json.MarshalIndent(a, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// ------------------------------------------------------------------ evaluation

// Opponent builds one opposing seat.
type Opponent struct {
	Name string
	New  func(rng *rand.Rand) engine.Bot
}

// BaseOpponents are the scripted bots every evaluation plays against.
func BaseOpponents() []Opponent {
	var out []Opponent
	for _, n := range []string{"greedy", "greedy-aggro", "greedy-miner", "random"} {
		f := bots.Factories[n]
		out = append(out, Opponent{n, func(*rand.Rand) engine.Bot { return f() }})
	}
	return out
}

// League adds the archive's elites to the base opponents (self-play against
// the population, so tuning cannot overfit to the scripted bots).
func League(a *Archive) []Opponent {
	out := BaseOpponents()
	if a == nil {
		return out
	}
	for _, e := range a.Elites {
		g := e.Genome.Clone()
		out = append(out, Opponent{fmt.Sprintf("elite%v", e.Cell), func(*rand.Rand) engine.Bot { return New(g) }})
	}
	return out
}

// EvalResult is the outcome of evaluating one genome.
type EvalResult struct {
	Fitness float64
	Desc    [2]float64
	Wins    int
	Games   int
}

// Score turns one game result into fitness for seat p: 1 for a win,
// otherwise up to 0.5 for ore and 0.1 for surviving.
func Score(r *engine.Result, p int, victory float64) float64 {
	if r.Winner == p {
		return 1
	}
	s := 0.4 * math.Min(1, r.Ore[p]/victory)
	if r.Alive[p] {
		s += 0.1
	}
	return s
}

// Evaluate plays g in len(seeds) games of n players against opponents drawn
// from pool. Seeds fix maps, seats and opponents, so two genomes evaluated on
// the same seeds face identical conditions.
func Evaluate(g Genome, pool []Opponent, seeds []int64, n int, cfg *engine.Config) EvalResult {
	var res EvalResult
	var st Stats
	st.FirstRigH = 0
	rigSum := 0.0
	for _, seed := range seeds {
		rng := rand.New(rand.NewSource(seed))
		seat := rng.Intn(n)
		me := New(g)
		seats := make([]engine.Bot, n)
		for i := range seats {
			if i == seat {
				seats[i] = me
			} else {
				seats[i] = pool[rng.Intn(len(pool))].New(rng)
			}
		}
		c := *cfg
		r := engine.New(seats, seed, &c, nil).Run()
		res.Fitness += Score(r, seat, cfg.VictoryOre)
		if r.Winner == seat {
			res.Wins++
		}
		st.PlayerAttacks += me.Stats.PlayerAttacks
		st.DormantAttacks += me.Stats.DormantAttacks
		if me.Stats.FirstRigH >= 0 {
			rigSum += me.Stats.FirstRigH
		} else {
			rigSum += 240
		}
		res.Games++
	}
	if res.Games > 0 {
		res.Fitness /= float64(res.Games)
		st.FirstRigH = rigSum / float64(res.Games)
	}
	res.Desc = Describe(st)
	return res
}

// LoadRanker reads {"weights": [...]} written by python/train_reinforce.py.
func LoadRanker(path string) ([]float64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r struct {
		Weights  []float64 `json:"weights"`
		Features []string  `json:"features"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(r.Weights) != NumFeatures {
		return nil, fmt.Errorf("%s: %d weights, want %d", path, len(r.Weights), NumFeatures)
	}
	for i, n := range r.Features {
		if i < len(FeatureNames) && n != FeatureNames[i] {
			return nil, fmt.Errorf("%s: feature %d is %q, engine has %q", path, i, n, FeatureNames[i])
		}
	}
	return r.Weights, nil
}
