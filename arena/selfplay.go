package arena

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"strings"
	"sync"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/learner"
	"tidebound/policy"
)

// SelfPlay trains every agent's own two networks with fast games: no LLM,
// no scripted players and nothing recorded, so thousands of games an hour on
// the CPU. Every seat is agent-1 … agent-10 with its persona, and each agent
// plays with its own networks, either
//
//   - its current networks (about 80% of seats; its decisions train them), or
//   - a past version of its networks from the league (about 20%, once there
//     is one), so it can't win by exploiting only the others' current play.
//
// Games for the next update are played while the current one is learned
// from. Reputations come from the last few hundred training games, so pacts
// and betrayals have consequences there too. Every EvalEvery updates the
// loop plays evaluation games with the networks playing their best choices.
type SelfPlay struct {
	Games       int // training games to play
	Parallel    int // games at once (default: CPUs)
	Batch       int // games per update (default 32: each agent learns from its 32 seats)
	LeagueEvery int // updates between league snapshots (default 10)
	LeagueSize  int // past versions kept (default 8)
	EvalEvery   int // updates between evaluations (default 25; 0 = never)
	EvalGames   int // games per evaluation opponent (default 24)
	// EvalEveryGames / LeagueEveryGames, when set (and EvalEvery /
	// LeagueEvery aren't), schedule checks and league snapshots every that
	// many training games, rounded to whole updates.
	EvalEveryGames   int
	LeagueEveryGames int
	// The guard stops a run whose agents have clearly got worse: when wins
	// against the run's start average below GuardBelow over the last
	// GuardChecks checks, every agent goes back to its best checked
	// networks (or the run's start) and Run returns an ErrRegressed error.
	// Defaults 3 and 0.35 (about 70 games: clearly below even); GuardBelow
	// < 0 turns it off.
	GuardChecks int
	GuardBelow  float64
	// GuardPairs is the size of the paired benchmark (pairs of games against
	// the run's start) that must confirm a decline before the guard stops
	// the run: its whole 95% interval must be below even. Default 50; a
	// negative value trusts the checks alone.
	GuardPairs int
	// Fixed are frozen lineups kept in the league for good (opponent
	// diversity: e.g. earlier versions that played a different style).
	// FixedShare of the league's seats (about 20% of all seats) go to them,
	// the rest to recent snapshots. Default share 0.5.
	Fixed      []Lineup
	FixedShare float64
	// PairedFixed (experiments) makes fixed lineups replace only recent
	// snapshots, drawn apart from the current/past draw (see seatKinds).
	PairedFixed bool
	fixed       []nets
	// evaluation only (Benchmark options): a fixed persona hint, and heads
	// that play their hint, by seat kind
	persona map[int]string
	hints   map[int]map[int]map[int]int // seat kind → model (0 tactics, 1 diplomacy) → head → heuristic feature
	noRes   map[int]bool                // seat kind → never offer attacks that commit the reserve
	atkHint map[int]float64             // seat kind → factor on the attack head's hint input
	rank    map[int]*AttackRank         // seat kind → re-rank the attack head's attacks (diagnostic)
	// RecordEvery > 0 records the orders of every RecordEvery-th training
	// game (it changes nothing in the game) and hands it to OnRecord, so
	// its positions can be rebuilt exactly later (cmd/tidepuzzle).
	RecordEvery int
	OnRecord    func(GameRecord) error
	// Start, when set, is the lineup the run started from (a resumed run);
	// checks, the guard and benchmarks measure against it. Default: the
	// networks as Run begins.
	Start *Lineup
	// Scenarios, with ScenarioShare > 0, makes about that share of training
	// games scenario-start games (see scenario.go). Whether game i is one is
	// a seeded draw of its own, so the seat kinds (the opponent schedule)
	// of game i are the same with or without scenarios. A scenario whose
	// restore fails is played as an ordinary game and counted.
	Scenarios     *ScenarioPool
	ScenarioShare float64
	// Stats, when set, is filled in as the run goes (between updates).
	Stats *TrainStats
	Seed  int64
	Cfg   *engine.Config // nil = default rules

	// OnUpdate is called after each update (every agent's models, with the
	// evaluation when one ran); OnGame after each training game. Errors stop
	// the loop.
	OnUpdate func(u []Update, eval map[string]float64) error
	OnGame   func(done int) error
}

// seatKinds is which seats of training game seed play current networks
// and which past ones (about 20%, once there are any): one of the frozen
// lineups kept for good (FixedShare of those seats) or a recent snapshot.
// With PairedFixed, the current/past draw is the same as without fixed
// lineups (they only replace recent snapshots, once the league has one), and
// the fixed-or-recent choice has a random stream of its own, so runs with
// and without fixed lineups put current networks in the same seats.
func (sp *SelfPlay) seatKinds(seed int64, league int) []int {
	krng := rand.New(rand.NewSource(seed))
	var frng *rand.Rand
	kinds := make([]int, Agents)
	past := league > 0 || len(sp.fixed) > 0
	if sp.PairedFixed {
		past = league > 0
	}
	for s := range kinds {
		if !past || krng.Float64() >= 0.2 {
			continue
		}
		if sp.PairedFixed {
			if len(sp.fixed) > 0 {
				if frng == nil {
					frng = rand.New(rand.NewSource(seed ^ 0xf1fed))
				}
				if frng.Float64() < sp.FixedShare {
					kinds[s] = seatFixed + frng.Intn(len(sp.fixed))
					continue
				}
			}
			kinds[s] = seatLeague
			continue
		}
		if len(sp.fixed) > 0 && (league == 0 || krng.Float64() < sp.FixedShare) {
			kinds[s] = seatFixed + krng.Intn(len(sp.fixed))
		} else {
			kinds[s] = seatLeague
		}
	}
	return kinds
}

// ErrRegressed is returned (wrapped) when the guard stopped a run.
var ErrRegressed = errors.New("training made the agents worse")

func (sp *SelfPlay) defaults() {
	if len(sp.fixed) != len(sp.Fixed) {
		sp.fixed = nil
		for _, l := range sp.Fixed {
			sp.fixed = append(sp.fixed, l.n)
		}
	}
	if sp.FixedShare <= 0 {
		sp.FixedShare = 0.5
	}
	if sp.GuardChecks <= 0 {
		sp.GuardChecks = 3
	}
	if sp.GuardBelow == 0 {
		sp.GuardBelow = 0.35
	}
	if sp.GuardPairs == 0 {
		sp.GuardPairs = 50
	}
	if sp.Parallel <= 0 {
		sp.Parallel = runtime.NumCPU()
	}
	if sp.Batch <= 0 {
		sp.Batch = 32
	}
	if sp.EvalEveryGames > 0 && sp.EvalEvery <= 0 { // schedules in games: the same for any batch size
		sp.EvalEvery = max(1, (sp.EvalEveryGames+sp.Batch/2)/sp.Batch)
	}
	if sp.LeagueEveryGames > 0 && sp.LeagueEvery <= 0 {
		sp.LeagueEvery = max(1, (sp.LeagueEveryGames+sp.Batch/2)/sp.Batch)
	}
	if sp.LeagueEvery <= 0 {
		sp.LeagueEvery = 10
	}
	if sp.LeagueSize <= 0 {
		sp.LeagueSize = 8
	}
	if sp.EvalGames <= 0 {
		sp.EvalGames = 24
	}
}

type netPair struct{ tac, dip *learner.Net }

// nets is every agent's networks at one moment.
type nets map[string]netPair

func snapshotAll(brains map[string]*Brains) nets {
	out := nets{}
	for _, a := range AgentNames() {
		t, d := brains[a].snapshot()
		out[a] = netPair{t, d}
	}
	return out
}

func freshAll() nets {
	out := nets{}
	t, d := learner.New(learner.TacticsSpec(), 1), learner.New(diplomat.DiplomacySpec(), 1)
	for _, a := range AgentNames() {
		out[a] = netPair{t, d}
	}
	return out
}

// rolling keeps reputations over the last few hundred games.
type rolling struct {
	mu   sync.Mutex
	recs []*history.Record
	prof map[string]history.Profile
}

func (r *rolling) add(rec *history.Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs = append(r.recs, rec)
	if len(r.recs) > 300 {
		r.recs = r.recs[len(r.recs)-300:]
	}
}

func (r *rolling) refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prof = map[string]history.Profile{}
	for k, v := range history.Profiles(r.recs) {
		r.prof[k] = *v
	}
}

type profiles map[string]history.Profile

func (p profiles) Profile(agent string) history.Profile {
	if v, ok := p[agent]; ok {
		return v
	}
	return history.Profile{Agent: agent, Reliability: 0.5, BetrayRate: 0.5}
}
func (p profiles) Lessons(string, int) []string { return nil }

func (r *rolling) snapshot() profiles {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := profiles{}
	for k, v := range r.prof {
		out[k] = v
	}
	return out
}

// specTally is one agent's specialist use over its check games.
type specTally struct {
	games, launched, attacks, withSpecs, packages, offered, relocated, placed, lost, hired float64
	resOffered, resTaken                                                                   float64
	escOffer, escWent                                                                      map[string]float64
}

// tallySpecs adds one current seat's specialist use: what its tactics
// launched and hired, and how many of its specialists ended the game captive.
func tallySpecs(specs map[string]*specTally, hires map[string]float64, name string, g *engine.Game, seat int, b engine.Bot) {
	t := specs[name]
	if t == nil {
		t = &specTally{}
		specs[name] = t
	}
	t.games++
	if a, ok := b.(*diplomat.Agent); ok {
		if pol, ok := a.Tactics.(*policy.Policy); ok {
			st := pol.Stats
			t.launched += float64(st.SpecsLaunched)
			t.attacks += float64(st.Attacks)
			t.withSpecs += float64(st.AttacksWithSpecs)
			t.relocated += float64(st.Relocations)
			t.placed += float64(st.Placements)
			t.packages += float64(st.PackageAttacks)
			t.offered += float64(st.PackagesOffered)
			t.resOffered += float64(st.ReserveOffered)
			t.resTaken += float64(st.ReserveAttacks)
			if t.escOffer == nil {
				t.escOffer, t.escWent = map[string]float64{}, map[string]float64{}
			}
			for k, n := range st.EscortOffered {
				t.escOffer[k] += float64(n)
				t.escWent[k] += float64(st.EscortWent[k])
			}
			for k, n := range st.Hires {
				hires[k] += float64(n)
				t.hired += float64(n)
			}
		}
	}
	captive := func(list []*engine.Specialist) {
		for _, x := range list {
			if x.Owner == seat && !x.Free() && !x.Dead {
				t.lost++
			}
		}
	}
	for _, p := range g.Ports {
		captive(p.Specs)
	}
	for _, sh := range g.Ships {
		captive(sh.Specs)
	}
}

// specMetrics adds, per agent and overall: specialists launched per game
// ("spec_launch/…"), share of attacks carrying one ("spec_attacks/…"; overall
// also "spec_packages", attacks planned around one), relocations, place-head
// moves ("spec_place/…") and specialists lost to capture per game, hires per game, and
// each kind's share of all hires ("hire/<kind>").
func specMetrics(out map[string]float64, specs map[string]*specTally, hires map[string]float64) {
	var all specTally
	for a, t := range specs {
		if t.games == 0 {
			continue
		}
		out["spec_launch/"+a] = t.launched / t.games
		out["spec_reloc/"+a] = t.relocated / t.games
		out["spec_place/"+a] = t.placed / t.games
		out["spec_lost/"+a] = t.lost / t.games
		out["spec_hired/"+a] = t.hired / t.games
		if t.attacks > 0 {
			out["spec_attacks/"+a] = t.withSpecs / t.attacks
		}
		all.games += t.games
		all.launched += t.launched
		all.attacks += t.attacks
		all.withSpecs += t.withSpecs
		all.relocated += t.relocated
		all.placed += t.placed
		all.packages += t.packages
		all.offered += t.offered
		all.resOffered += t.resOffered
		all.resTaken += t.resTaken
		if all.escOffer == nil {
			all.escOffer, all.escWent = map[string]float64{}, map[string]float64{}
		}
		for k, n := range t.escOffer {
			all.escOffer[k] += n
			all.escWent[k] += t.escWent[k]
		}
		all.lost += t.lost
		all.hired += t.hired
	}
	if all.games == 0 {
		return
	}
	out["spec_launch"] = all.launched / all.games
	out["spec_reloc"] = all.relocated / all.games
	out["spec_place"] = all.placed / all.games
	// diagnostics: opportunities and how they were taken
	out["pkg_offered"] = all.offered / all.games
	if all.offered > 0 {
		out["pkg_taken"] = all.packages / all.offered
	}
	out["res_offered"] = all.resOffered / all.games // attacks offered that commit the reserve
	if all.resOffered > 0 {
		out["res_taken"] = all.resTaken / all.resOffered
	}
	if all.launched > 0 {
		out["spec_lost_per_sent"] = all.lost / all.launched
	}
	for k, n := range all.escOffer {
		out["esc_offer/"+k] = n / all.games
		if n > 0 {
			out["esc_go/"+k] = all.escWent[k] / n
		}
	}
	out["spec_lost"] = all.lost / all.games
	if all.attacks > 0 {
		out["spec_attacks"] = all.withSpecs / all.attacks
		out["spec_packages"] = all.packages / all.attacks
	}
	if all.hired > 0 {
		for k, n := range hires {
			out["hire/"+k] = n / all.hired
		}
	}
}

// Behaviour adds each agent's recent record (what its persona is read from,
// diplomat.PersonaOf) to an evaluation: "betray/agent-3" (share of games with
// a broken pact), "reliable/…" (pacts kept), "accept/…" (offers accepted) and
// "games/…" (games it is read from).
func Behaviour(eval map[string]float64, mem diplomat.ProfileSource) {
	if eval == nil {
		return
	}
	for _, a := range AgentNames() {
		p := mem.Profile(a)
		eval["games/"+a] = float64(p.Games)
		eval["betray/"+a] = p.BetrayRate
		eval["reliable/"+a] = p.Reliability
		eval["accept/"+a] = diplomat.AcceptRate(p)
	}
}

// seat kinds in a game
const (
	seatCurrent = iota
	seatLeague  // a past version of the agent's networks
	seatStart   // fresh, untrained networks (evaluation only)
	seatFirst   // the networks as this run started (evaluation only)
	seatFixed   // a frozen lineup kept in the league for good (seatFixed+i: the i-th)
)

// buildSeats makes agent-1 … agent-N seats of the given kinds, each with its
// own networks.
func (sp *SelfPlay) buildSeats(kinds []int, cur, start, first nets, league []nets, mem diplomat.ProfileSource, rng *rand.Rand,
	seed int64, greedy bool) []engine.Bot {
	var seats []engine.Bot
	for i, k := range kinds {
		name := AgentNames()[i%Agents]
		persona := AgentPersona(mem, name)
		if p, ok := sp.persona[min(k, seatFixed)]; ok { // evaluation: a fixed persona hint for this side
			persona = p
		}
		a := diplomat.NewAgent(name, persona, diplomat.NewNetBrain(persona, nil), policy.New(policy.DefaultGenome()), nil, mem)
		a.SelfMade = true
		n := cur[name]
		switch k {
		case seatLeague:
			n = league[rng.Intn(len(league))][name]
		case seatStart:
			n = start[name]
		case seatFirst:
			n = first[name]
		default:
			if k >= seatFixed {
				n = sp.fixed[k-seatFixed][name]
			}
		}
		AttachNets(a, n.tac, n.dip, seed*31+int64(i), k == seatCurrent && !greedy)
		if greedy {
			setGreedy(a)
		}
		if h := sp.hints[min(k, seatFixed)]; h != nil { // evaluation: some heads play their hint
			setHints(a, h)
		}
		if f, ok := sp.atkHint[min(k, seatFixed)]; ok {
			SetAttackHint(a, f)
		}
		if rk := sp.rank[min(k, seatFixed)]; rk != nil {
			attachRanker(a, rk)
		}
		if sp.noRes[min(k, seatFixed)] {
			if p, ok := a.Tactics.(*policy.Policy); ok {
				p.NoReserve = true
			}
		}
		seats = append(seats, a)
	}
	return seats
}

func setGreedy(a *diplomat.Agent) {
	if p, ok := a.Tactics.(*policy.Policy); ok {
		if s, ok := p.Learner.(*learner.Sampler); ok {
			s.Greedy = true
		}
	}
	if nb := netBrain(a); nb != nil {
		if s, ok := nb.Net.(*learner.Sampler); ok {
			s.Greedy = true
		}
	}
}

type played struct {
	g     *engine.Game
	seats []engine.Bot
	kinds []int
	// attack decisions of the learning seats (training games only), and
	// how many such seats played
	diag  policy.AttackDiag
	diagN float64
	// scenario is a scenario-start game's restart hour (0: an ordinary
	// game); restoreErr a scenario that couldn't be restored (the game was
	// then played ordinarily)
	scenario   float64
	third      int
	restoreErr error
}

// TrainStats is what a training run played and learned from, so runs with
// different game mixes can be compared by experience as well as by games.
type TrainStats struct {
	Games          int     `json:"games"`
	ScenarioGames  int     `json:"scenario_games"`
	ScenarioFailed int     `json:"scenario_restore_failed"`
	SimHours       float64 `json:"sim_hours"`         // game hours played by the training networks (after restarts)
	PrefixHours    float64 `json:"prefix_hours"`      // game hours replayed before restarts (source networks, not learned from)
	TacticsSteps   int     `json:"tactics_steps"`     // on-policy decisions recorded for PPO
	DiplomacySteps int     `json:"diplomacy_steps"`   // the same, diplomacy networks
	LearningSeats  int     `json:"learning_seats"`    // seat-games with recorded decisions
	Updates        int     `json:"updates"`           // PPO updates (every agent learns at each)
	ScenarioThird  [3]int  `json:"scenario_by_third"` // scenario games by third of their source game
	FirstFailure   string  `json:"first_restore_failure,omitempty"`
	// Seats counts seat-games by kind ("current", "recent", "fixed 0", …);
	// CurrentByAgent the current-network seat-games of each agent.
	Seats          map[string]int `json:"seats"`
	CurrentByAgent map[string]int `json:"current_by_agent"`
	// Health is the mean of the updates' training signals per model family
	// ("tactics/explained_var", …) over the whole run, Late over its last
	// 100 updates.
	Health map[string]float64 `json:"health"`
	Late   map[string]float64 `json:"health_last_100"`
	// NonFinite counts update signals that were NaN or infinite (invalid
	// updates); 0 in a healthy run.
	NonFinite int `json:"non_finite_signals"`
	health    []map[string]float64
}

// addHealth records one update's training signals.
func (st *TrainStats) addHealth(ups []Update) {
	sum, n := map[string]float64{}, map[string]float64{}
	for _, u := range ups {
		m := u.Metrics
		fam := "tactics"
		if strings.Contains(m.Model, "dipl") {
			fam = "diplomacy"
		}
		sig := map[string]float64{"explained_var": m.ExplainedVar, "adv_std": m.AdvStd, "kl": m.KL,
			"clip_frac": m.ClipFrac, "grad_norm": m.GradNorm, "value_loss": m.ValueLoss,
			"explained_var_base": m.ExplainedVarBase, "value_bias": m.ValueBias}
		if m.ResGradNorm != 0 || m.ResidualStd != 0 { // residual critic (critic experiment)
			sig["residual_std"], sig["res_grad_norm"] = m.ResidualStd, m.ResGradNorm
		}
		ent, ne := 0.0, 0.0
		for _, e := range m.Entropy {
			ent, ne = ent+e, ne+1
		}
		if ne > 0 {
			sig["entropy"] = ent / ne
		}
		for h, v := range m.ExplainedVarByHead {
			sig["explained_var/"+h] = v
		}
		if c := m.Capacity; c != nil { // widened policy heads (capacity experiment)
			for k, v := range map[string]float64{"old_update": c.OldUpdate, "new_update": c.NewUpdate, "new_in_update": c.NewInUpdate,
				"new_out_norm": c.NewOutNorm, "old_rms": c.OldRMS, "new_rms": c.NewRMS, "corr": c.Corr, "ablation_kl": c.AblationKL,
				"new_act_var": c.NewActVar, "new_saturated": c.NewSat} {
				sig["capacity_"+k] = v
			}
			for h, v := range c.AblationKLByHead {
				sig["capacity_ablation_kl/"+h] = v
			}
		}
		for k, v := range sig {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				st.NonFinite++
				continue
			}
			sum[fam+"/"+k] += v
			n[fam+"/"+k]++
		}
	}
	one := map[string]float64{}
	for k, v := range sum {
		one[k] = v / n[k]
	}
	st.health = append(st.health, one)
	mean := func(list []map[string]float64) map[string]float64 {
		s, c := map[string]float64{}, map[string]float64{}
		for _, m := range list {
			for k, v := range m {
				s[k] += v
				c[k]++
			}
		}
		for k := range s {
			s[k] /= c[k]
		}
		return s
	}
	st.Health = mean(st.health)
	st.Late = mean(st.health[max(0, len(st.health)-100):])
}

func seatKindName(k int) string {
	switch {
	case k == seatCurrent:
		return "current"
	case k == seatLeague:
		return "recent"
	case k >= seatFixed:
		return fmt.Sprintf("fixed %d", k-seatFixed)
	}
	return fmt.Sprintf("kind %d", k)
}

func (sp *SelfPlay) play(kinds []int, cur, start, first nets, league []nets, mem diplomat.ProfileSource, seed int64,
	greedy bool, record ...bool) played {
	rng := rand.New(rand.NewSource(seed))
	seats := sp.buildSeats(kinds, cur, start, first, league, mem, rng, seed, greedy)
	var cfg *engine.Config
	if sp.Cfg != nil {
		c := *sp.Cfg
		cfg = &c
	}
	out := played{seats: seats, kinds: kinds}
	if !greedy { // training: watch how the learning seats' attack heads choose
		for s, k := range kinds {
			if k != seatCurrent {
				continue
			}
			ag, _ := seats[s].(*diplomat.Agent)
			if ag == nil {
				continue
			}
			if p := TacticsOf(ag); p != nil {
				if smp, ok := p.Learner.(*learner.Sampler); ok {
					watchAttacks(p, smp, &out.diag)
					out.diagN++
				}
			}
		}
	}
	g := engine.New(seats, seed, cfg, AgentNames()[:len(kinds)])
	g.RecordOrders = len(record) > 0 && record[0] // only logs orders; changes nothing in the game
	g.Run()
	out.g = g
	return out
}

// Run plays the training games and updates every agent's trainers in place.
func (sp *SelfPlay) Run(ctx context.Context, brains map[string]*Brains) error {
	sp.defaults()
	mem := &rolling{}
	start := freshAll()
	first := snapshotAll(brains) // where this run started, to measure it by
	if sp.Start != nil {         // a resumed run: its true start
		first = sp.Start.n
	}
	// guard: recent wins against the start, and the best networks checked
	best, bestAvg, bestAt := first, 0.5, 0
	var guard []float64
	var (
		leagueMu sync.Mutex
		league   []nets
	)
	leagueNow := func() []nets {
		leagueMu.Lock()
		defer leagueMu.Unlock()
		return append([]nets(nil), league...)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// producer: plays batches of games with the networks as they are when
	// the batch starts, one batch ahead of the learning below
	batches := make(chan []played, 1)
	go func() {
		defer close(batches)
		for scheduled := 0; scheduled < sp.Games && ctx.Err() == nil; {
			n := min(sp.Batch, sp.Games-scheduled)
			cur := snapshotAll(brains)
			lg := leagueNow()
			snap := mem.snapshot()
			results := make([]played, n)
			var wg sync.WaitGroup
			jobs := make(chan int)
			for w := 0; w < min(sp.Parallel, n); w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := range jobs {
						seed := sp.Seed*1_000_003 + int64(scheduled+i)
						kinds := sp.seatKinds(seed, len(lg))
						if sp.Scenarios != nil && sp.ScenarioShare > 0 {
							srng := rand.New(rand.NewSource(seed ^ 0x5ce4a71))
							if srng.Float64() < sp.ScenarioShare {
								sc := sp.Scenarios.Scenarios[srng.Intn(len(sp.Scenarios.Scenarios))]
								p, err := sp.playScenario(kinds, cur, lg, snap, seed, sc)
								if err == nil {
									p.third = sc.Third
									results[i] = p
									continue
								}
								results[i] = sp.play(kinds, cur, start, first, lg, snap, seed, false)
								results[i].restoreErr = err
								continue
							}
						}
						rec := sp.RecordEvery > 0 && (scheduled+i)%sp.RecordEvery == 0
						results[i] = sp.play(kinds, cur, start, first, lg, snap, seed, false, rec)
					}
				}()
			}
			for i := 0; i < n; i++ {
				jobs <- i
			}
			close(jobs)
			wg.Wait()
			scheduled += n
			select {
			case batches <- results:
			case <-ctx.Done():
				return
			}
		}
	}()

	rng := rand.New(rand.NewSource(sp.Seed))
	updates, done := 0, 0
	var diag policy.AttackDiag // training attack decisions since the last check
	diagN := 0.0
	for results := range batches {
		games := map[string][]AgentGames{}
		for _, p := range results {
			for agent, ag := range LearnGames(p.g, p.seats) {
				games[agent] = append(games[agent], ag)
				if st := sp.Stats; st != nil {
					for _, s := range ag.Tactics.Seats {
						st.TacticsSteps += len(s.Steps)
					}
					for _, s := range ag.Diplomacy.Seats {
						st.DiplomacySteps += len(s.Steps)
					}
					st.LearningSeats++
				}
			}
			if st := sp.Stats; st != nil {
				if st.Seats == nil {
					st.Seats, st.CurrentByAgent = map[string]int{}, map[string]int{}
				}
				for s, k := range p.kinds {
					st.Seats[seatKindName(k)]++
					if k == seatCurrent {
						st.CurrentByAgent[p.g.Players[s].Name]++
					}
				}
				st.Games++
				st.SimHours += p.g.Result.Hours - p.scenario
				st.PrefixHours += p.scenario
				if p.scenario > 0 {
					st.ScenarioGames++
					st.ScenarioThird[p.third]++
				}
				if p.restoreErr != nil {
					st.ScenarioFailed++
					if st.FirstFailure == "" {
						st.FirstFailure = p.restoreErr.Error()
					}
				}
			}
			// reputations come from ordinary games only: a scenario game's
			// record includes its replayed prefix, played by the source networks
			if p.scenario == 0 {
				mem.add(history.FromGame(p.g, Seats(p.g)))
			}
			diag.Merge(p.diag)
			diagN += p.diagN
			if p.g.RecordOrders && sp.OnRecord != nil {
				if err := sp.OnRecord(RecordOf(p.g)); err != nil {
					return err
				}
			}
			done++
			if sp.OnGame != nil {
				if err := sp.OnGame(done); err != nil {
					return err
				}
			}
		}
		mem.refresh()
		ups := LearnAll(brains, games)
		updates++
		if sp.Stats != nil {
			sp.Stats.Updates++
			sp.Stats.addHealth(ups)
		}
		if updates%sp.LeagueEvery == 0 {
			leagueMu.Lock()
			league = append(league, snapshotAll(brains))
			if len(league) > sp.LeagueSize {
				league = league[1:]
			}
			leagueMu.Unlock()
		}
		var eval map[string]float64
		var regressed error
		if sp.EvalEvery > 0 && updates%sp.EvalEvery == 0 {
			snap := mem.snapshot()
			cur := snapshotAll(brains)
			eval = sp.Evaluate(ctx, cur, start, first, leagueNow(), snap, rng.Int63())
			Behaviour(eval, snap)
			// how the attack heads chose in training (temperature 1) since
			// the last check: "att_*" (see policy.AttackDiag)
			diag.Metrics(eval, "att_", diagN)
			diag, diagN = policy.AttackDiag{}, 0
			if v, ok := eval["win_vs_run_start"]; ok {
				guard = append(guard, v)
				if n := sp.GuardChecks; len(guard) >= n {
					avg := 0.0
					for _, x := range guard[len(guard)-n:] {
						avg += x / float64(n)
					}
					if avg > bestAvg { // the best networks checked so far
						best, bestAvg, bestAt = cur, avg, updates
					}
					if sp.GuardBelow >= 0 && avg < sp.GuardBelow {
						// checks are small and looked at again and again, so a low
						// average happens by chance; confirm with a paired benchmark
						// before stopping (GuardPairs pairs; 0 = trust the checks)
						confirmed, share, hi := true, avg, avg
						if sp.GuardPairs > 0 {
							r := Benchmark(ctx, Lineup{cur}, Lineup{first}, sp.GuardPairs, rng.Int63(), sp.Parallel, sp.Cfg)
							confirmed, share, hi = r.ShareHi < 0.5, r.Share, r.ShareHi
							eval["guard_bench_share"], eval["guard_bench_hi"] = r.Share, r.ShareHi
						}
						if confirmed {
							for a, b := range brains {
								b.Tactics.Restore(best[a].tac)
								b.Diplomacy.Restore(best[a].dip)
							}
							eval["guard_restored"] = float64(bestAt)
							regressed = fmt.Errorf("%w: won %.0f%% against this run's start over the last %d checks, and %.0f%% "+
								"(at most %.0f%%) in a paired benchmark; restored the networks from update %d of this run",
								ErrRegressed, 100*avg, n, 100*share, 100*hi, bestAt)
						} else {
							eval["guard_cleared"] = share
							guard = guard[:0] // a fresh window: the benchmark found no clear decline
						}
					}
				}
			}
		}
		if sp.OnUpdate != nil {
			if err := sp.OnUpdate(ups, eval); err != nil {
				return err
			}
		}
		if regressed != nil {
			return regressed
		}
	}
	return ctx.Err()
}

// Evaluate plays the agents' current networks (best choices, no
// exploration) in half the seats against two opponents and reports their
// share of wins and score: the untrained networks ("start") and a mix of
// the agents' own earlier versions from the league ("past", each seat a
// random one of up to 8 past versions, some hundreds to thousands of games
// back), plus the networks as this run started ("run_start": the clearest
// sign of slow progress, since league versions are close to the current
// ones). 1/2 is even; above it the current networks are better. It also
// counts pacts and betrayals, and each agent's share of wins as current.
func (sp *SelfPlay) Evaluate(ctx context.Context, cur, start, first nets, league []nets, mem diplomat.ProfileSource, seed int64) map[string]float64 {
	sp.defaults()
	out := map[string]float64{}
	opps := []struct {
		name string
		kind int
	}{{"start", seatStart}}
	if first != nil {
		opps = append(opps, struct {
			name string
			kind int
		}{"run_start", seatFirst})
	}
	if len(league) > 0 {
		opps = append(opps, struct {
			name string
			kind int
		}{"past", seatLeague})
	}
	allGames, breaks, pacts := 0.0, 0.0, 0.0
	agentWins, agentGames := map[string]float64{}, map[string]float64{}
	specs := map[string]*specTally{} // current seats' specialist use, by agent
	hires := map[string]float64{}
	for _, opp := range opps {
		n := sp.EvalGames
		res := make([]played, n)
		var wg sync.WaitGroup
		jobs := make(chan int)
		for w := 0; w < min(sp.Parallel, n); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					kinds := make([]int, Agents)
					for s := range kinds {
						kinds[s] = seatCurrent
						if (s+i)%2 == 1 { // alternate who sits where
							kinds[s] = opp.kind
						}
					}
					res[i] = sp.play(kinds, cur, start, first, league, mem, seed+int64(i), true)
				}
			}()
		}
		for i := 0; i < n && ctx.Err() == nil; i++ {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		wins, games, scoreCur, scoreOpp, nCur, nOpp := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
		for _, p := range res {
			if p.g == nil || p.g.Result == nil {
				continue
			}
			games++
			rewards := PlacementRewards(p.g)
			for s, k := range p.kinds {
				sc := rewards[s]
				name := p.g.Players[s].Name
				if k == seatCurrent {
					scoreCur += sc
					nCur++
					agentGames[name]++
					tallySpecs(specs, hires, name, p.g, s, p.seats[s])
					if p.g.Result.Winner == s {
						wins++
						agentWins[name]++
					}
				} else {
					scoreOpp += sc
					nOpp++
				}
			}
			for _, k := range p.g.Pacts {
				if k.Status == engine.PactBroken && p.kinds[k.BrokenBy] == seatCurrent {
					breaks++
				}
				if k.Status == engine.PactActive || k.Status == engine.PactEnded || k.Status == engine.PactBroken {
					pacts++
				}
			}
		}
		if games == 0 {
			continue
		}
		allGames += games
		out["win_vs_"+opp.name] = wins / games
		if nCur > 0 && nOpp > 0 { // 1/2 = the same average place reward; 1 = +1 against -1
			out["score_vs_"+opp.name] = 0.5 + (scoreCur/nCur-scoreOpp/nOpp)/4
		}
	}
	out["eval_games"] = float64(sp.EvalGames) // per opponent, for the margin of error
	if allGames > 0 {
		out["betrayals_per_game"] = breaks / allGames
		out["pacts_per_game"] = pacts / allGames
	}
	for a, g := range agentGames { // each agent's win rate when playing its current networks
		out["agent_win/"+a] = agentWins[a] / g
	}
	specMetrics(out, specs, hires)
	return out
}

// watchAttacks tallies a learning seat's attack decisions into d: the
// options as the policy built them (Trace) with the probabilities the
// network played with (Probe). Changes no choice.
func watchAttacks(p *policy.Policy, smp *learner.Sampler, d *policy.AttackDiag) {
	var lastP []float64
	smp.Probe = func(h int, _ [][]float64, pr []float64, _ int) {
		if h == int(policy.HeadAttack) {
			lastP = append(lastP[:0], pr...)
		}
	}
	p.Trace = &policy.Trace{Attack: func(cands []policy.Candidate, chosen, pick int) {
		if len(lastP) != len(cands) {
			return
		}
		opts := make([][]float64, len(cands))
		for i, c := range cands {
			opts[i] = c.Features
		}
		d.Add(opts, lastP, chosen, pick)
	}}
}
