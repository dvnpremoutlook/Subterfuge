// Package arena names every kind of seat (scripted bots, tuned policies,
// scripted diplomats, LLM diplomats), plays games between them and records
// the results in the history store.
package arena

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"tidebound/bots"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/learner"
	"tidebound/policy"
	"tidebound/rl"
)

// Options configure a roster.
type Options struct {
	Archive *policy.Archive // tuned genomes; nil = DefaultGenome
	Store   *history.Store  // JSONL game records (and memory, unless Memory is set); nil = none
	// Memory overrides where agents read reputations and lessons from (for
	// example a Postgres snapshot). nil = Store.
	Memory diplomat.ProfileSource
	// LLM builds the LLM brain for a persona; nil = diplomat.NewLLM.
	LLM     func(persona string) *diplomat.LLM
	Ranker  []float64 // linear re-ranker weights (python/train_reinforce.py) for the "ranked" seat
	Reflect bool      // ask LLM agents for a lesson after each game
	Variety float64   // chance an agent starts on a random elite (default 0.3)

	// RL turns LLM seats into learners: each decision samples a group of
	// candidates, scores them by playouts and records them for training.
	// Learners are llm-* seats whose version (after "@") equals RLVersion;
	// with RLVersion empty, every llm-* seat except "@base" learns.
	RL        *rl.Config
	RLVersion string
	// LoraLoaded says the model server has an adapter loaded: "@base" seats
	// then play with it switched off, every other llm-* seat with it on.
	LoraLoaded bool

	// Tactics and Diplomacy are the two networks agent-N seats play with:
	// each game plays snapshots (sampling, so it explores) and Learn updates
	// them. nil = a fresh, untrained network that is not trained.
	Tactics   *learner.Trainer
	Diplomacy *learner.Trainer
	// Voice has an LLM write agent-N's chat from the diplomacy network's
	// decisions (and rewrite its identity after a game, with Reflect).
	// Without it, agents only act: pacts, answers, betrayals, no text.
	Voice bool
}

// AgentPersona is the fixed style of agent-N: the scripted persona its
// diplomacy starts from and that it is told it has (an input to the network).
func AgentPersona(name string) string {
	n, _ := strconv.Atoi(strings.TrimPrefix(name, "agent-"))
	ps := diplomat.PersonaNames()
	return ps[(max(1, n)-1)%len(ps)]
}

// Agents is how many self-made agents (agent-1 … agent-N) exist.
const Agents = 10

// AgentNames lists agent-1 … agent-10.
func AgentNames() []string {
	var out []string
	for i := 1; i <= Agents; i++ {
		out = append(out, fmt.Sprintf("agent-%d", i))
	}
	return out
}

// IsAgent reports whether name is a self-made agent seat (agent-N).
func IsAgent(name string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "agent-"))
	return strings.HasPrefix(name, "agent-") && err == nil && n >= 1 && n <= Agents
}

// Roster builds seats by name.
type Roster struct{ Opt Options }

// New returns a roster.
func New(opt Options) *Roster {
	if opt.Variety == 0 {
		opt.Variety = 0.3
	}
	return &Roster{opt}
}

// mix is a policy that draws its genome from the archive each game.
type mix struct {
	*policy.Policy
	arch *policy.Archive
}

func (m *mix) Setup(p int, rng *rand.Rand, cfg *engine.Config) {
	if m.arch != nil && len(m.arch.Elites) > 0 {
		m.G = m.arch.Sample(rng).Genome.Clone()
	}
	m.Policy.Setup(p, rng, cfg)
}

// Names lists every seat name.
func (r *Roster) Names() []string {
	out := bots.Names()
	out = append(out, "tuned", "tuned-mix", "ranked")
	out = append(out, AgentNames()...)
	for _, p := range diplomat.PersonaNames() {
		out = append(out, "dip-"+p, "llm-"+p)
	}
	sort.Strings(out)
	return out
}

// Kind classifies a seat name: "bot", "scripted" or "llm".
// SplitVersion splits "llm-strategist@v2" into "llm-strategist" and "v2".
func SplitVersion(name string) (base, version string) {
	base, version, _ = strings.Cut(name, "@")
	return base, version
}

// Kind classifies a seat name: "bot", "scripted" or "llm".
func Kind(name string) string {
	switch {
	case strings.HasPrefix(name, "llm-"), IsAgent(name):
		return "llm"
	case strings.HasPrefix(name, "dip-"):
		return "scripted"
	}
	return "bot"
}

// Bot builds the seat called name.
func (r *Roster) Bot(name string) (engine.Bot, error) {
	if f := bots.Factories[name]; f != nil {
		return f(), nil
	}
	o := r.Opt
	switch name {
	case "tuned":
		g := policy.DefaultGenome()
		if o.Archive != nil {
			if b := o.Archive.Best(); b != nil {
				g = b.Genome.Clone()
			}
		}
		return policy.New(g), nil
	case "tuned-mix":
		return &mix{policy.New(policy.DefaultGenome()), o.Archive}, nil
	case "ranked":
		if o.Ranker == nil {
			return nil, fmt.Errorf("seat \"ranked\" needs ranker weights (-ranker)")
		}
		g := policy.DefaultGenome()
		if o.Archive != nil {
			if b := o.Archive.Best(); b != nil {
				g = b.Genome.Clone()
			}
		}
		p := policy.New(g)
		p.Chooser = policy.LinearChooser(o.Ranker)
		return p, nil
	}
	if IsAgent(name) {
		return r.agent(name), nil
	}
	base, version := SplitVersion(name)
	kind, persona, ok := strings.Cut(base, "-")
	if version != "" && kind != "llm" {
		return nil, fmt.Errorf("seat %q: only llm-* seats take a version", name)
	}
	if !ok || diplomat.Personas[persona] == "" || (kind != "dip" && kind != "llm") {
		return nil, fmt.Errorf("unknown seat %q (known: %s)", name, strings.Join(r.Names(), ", "))
	}
	mem := o.Memory
	if mem == nil && o.Store != nil {
		mem = o.Store
	}
	var brain diplomat.Brain = diplomat.NewScripted(persona, 0)
	var fallback diplomat.Brain
	if kind == "llm" {
		mk := o.LLM
		if mk == nil {
			mk = diplomat.NewLLM
		}
		l := mk(persona)
		if o.LoraLoaded {
			scale := 1.0
			if version == "base" {
				scale = 0
			}
			l.LoraScale = &scale
		}
		brain, fallback = l, diplomat.NewScripted(persona, 0)
		if o.RL != nil && version != "base" && (o.RLVersion == "" || o.RLVersion == version) {
			brain = &rl.Brain{LLM: l, Cfg: *o.RL, Agent: name, Version: version, StandIn: r.StandIn}
		}
	}
	a := diplomat.NewAgent(name, persona, brain, nil, o.Archive, mem)
	a.Fallback, a.Variety = fallback, o.Variety
	return a, nil
}

// agent builds agent-N: the diplomacy network (optionally voiced by an LLM)
// and the tactics network, attached per game in Setup.
func (r *Roster) agent(name string) *diplomat.Agent {
	o := r.Opt
	mem := o.Memory
	if mem == nil && o.Store != nil {
		mem = o.Store
	}
	persona := AgentPersona(name)
	var brain diplomat.Brain = diplomat.NewNetBrain(persona, nil)
	if o.Voice {
		mk := o.LLM
		if mk == nil {
			mk = diplomat.NewLLM
		}
		brain = &diplomat.Voiced{Inner: brain, LLM: mk("agent")}
	}
	a := diplomat.NewAgent(name, persona, brain, policy.New(policy.DefaultGenome()), nil, mem)
	a.SelfMade = true
	return a
}

// netBrain finds the diplomacy network brain inside an agent, if any.
func netBrain(a *diplomat.Agent) *diplomat.NetBrain {
	switch b := a.Brain.(type) {
	case *diplomat.NetBrain:
		return b
	case *diplomat.Voiced:
		nb, _ := b.Inner.(*diplomat.NetBrain)
		return nb
	}
	return nil
}

// AttachNets gives an agent seat its two networks for one game. record
// keeps its decisions for training.
func AttachNets(a *diplomat.Agent, tac, dip *learner.Net, seed int64, record bool) {
	if p, ok := a.Tactics.(*policy.Policy); ok && tac != nil {
		p.Learner = &learner.Sampler{Net: tac, Rng: rand.New(rand.NewSource(seed)), NoRecord: !record}
	}
	if nb := netBrain(a); nb != nil && dip != nil {
		nb.Net = &learner.Sampler{Net: dip, Rng: rand.New(rand.NewSource(seed ^ 0x5eed)), NoRecord: !record}
	}
}

func snapshot(t *learner.Trainer, spec learner.Spec) *learner.Net {
	if t != nil {
		return t.Snapshot()
	}
	return learner.New(spec, 1)
}

// Setup builds a game between the named seats without running it.
func (r *Roster) Setup(names []string, seed int64, cfg *engine.Config) (*engine.Game, []engine.Bot, error) {
	var seats []engine.Bot
	for _, n := range names {
		b, err := r.Bot(n)
		if err != nil {
			return nil, nil, err
		}
		seats = append(seats, b)
	}
	g := engine.New(seats, seed, cfg, names)
	var tac, dip *learner.Net
	for i, b := range seats { // agent seats share one snapshot of each network
		a, ok := b.(*diplomat.Agent)
		if !ok || netBrain(a) == nil {
			continue
		}
		if tac == nil {
			tac, dip = snapshot(r.Opt.Tactics, learner.TacticsSpec()), snapshot(r.Opt.Diplomacy, diplomat.DiplomacySpec())
		}
		AttachNets(a, tac, dip, seed*7919+int64(i), r.Opt.Tactics != nil || r.Opt.Diplomacy != nil)
	}
	for _, b := range seats { // RL brains copy the live game for playouts
		if a, ok := b.(*diplomat.Agent); ok {
			if at, ok := a.Brain.(interface{ AttachGame(*engine.Game) }); ok {
				at.AttachGame(g)
			}
		}
	}
	return g, seats, nil
}

// StandIn builds the fast scripted player that represents a seat in RL
// playouts: llm-<persona> (any version) becomes dip-<persona>, everything
// else plays as itself. Stand-ins read no reputations.
func (r *Roster) StandIn(seatName string) engine.Bot {
	base, _ := SplitVersion(seatName)
	if strings.HasPrefix(base, "llm-") {
		base = "dip-" + strings.TrimPrefix(base, "llm-")
	}
	plain := &Roster{Opt: Options{Archive: r.Opt.Archive, Ranker: r.Opt.Ranker, Variety: r.Opt.Variety}}
	b, err := plain.Bot(base)
	if err != nil {
		return bots.NewPassive()
	}
	return b
}

// Update is one model's training step after a game.
type Update struct {
	Metrics learner.Metrics
	Net     *learner.Net
}

// Reward is a seat's training reward: its final score (1 for a win, else up
// to 0.5 for ore and survival), minus 0.05 per pact a loyal agent broke, so
// the loyal persona stays loyal unless betrayal clearly pays.
func Reward(g *engine.Game, seat int) float64 {
	r := policy.Score(g.Result, seat, g.Cfg.VictoryOre)
	if AgentPersona(g.Players[seat].Name) == "loyal" && IsAgent(g.Players[seat].Name) {
		n := 0
		for _, k := range g.Pacts {
			if k.Status == engine.PactBroken && k.BrokenBy == seat {
				n++
			}
		}
		r -= math.Min(0.2, 0.05*float64(n))
	}
	return r
}

// LearnGames turns a finished game into training data for each model: every
// recording agent seat's decisions, judged against all seats' rewards.
func LearnGames(g *engine.Game, seats []engine.Bot) (tac, dip learner.Game) {
	var all []float64
	for i := range seats {
		all = append(all, Reward(g, i))
	}
	tac.Rewards, dip.Rewards = all, all
	for i, b := range seats {
		a, ok := b.(*diplomat.Agent)
		if !ok {
			continue
		}
		if p, ok := a.Tactics.(*policy.Policy); ok {
			if sm, ok := p.Learner.(*learner.Sampler); ok && !sm.NoRecord {
				tac.Seats = append(tac.Seats, learner.Seat{Steps: sm.Steps, Reward: all[i]})
			}
		}
		if nb := netBrain(a); nb != nil {
			if sm, ok := nb.Net.(*learner.Sampler); ok && !sm.NoRecord {
				dip.Seats = append(dip.Seats, learner.Seat{Steps: sm.Steps, Reward: all[i]})
			}
		}
	}
	return tac, dip
}

// Learn trains both networks on one finished game (when they have trainers)
// and returns each model's update.
func (r *Roster) Learn(g *engine.Game, seats []engine.Bot) []Update {
	if g.Result == nil {
		return nil
	}
	tg, dg := LearnGames(g, seats)
	var out []Update
	for _, x := range []struct {
		t *learner.Trainer
		g learner.Game
	}{{r.Opt.Tactics, tg}, {r.Opt.Diplomacy, dg}} {
		if x.t == nil || len(x.g.Seats) == 0 {
			continue
		}
		m, n := x.t.Learn([]learner.Game{x.g})
		out = append(out, Update{m, n})
	}
	return out
}

// Seats describes the seats of a game for records.
func Seats(g *engine.Game) []history.Seat {
	var hs []history.Seat
	for i, p := range g.Players {
		hs = append(hs, history.Seat{Seat: i, Agent: p.Name, Kind: Kind(p.Name)})
	}
	return hs
}

// Play runs one game between the named seats and records it.
func (r *Roster) Play(names []string, seed int64, cfg *engine.Config, snapshotEveryH float64) (*engine.Game, *history.Record, error) {
	g, seats, err := r.Setup(names, seed, cfg)
	if err != nil {
		return nil, nil, err
	}
	g.SnapshotEveryH = snapshotEveryH
	g.Run()
	rec := r.Record(g, seats)
	if r.Opt.Store != nil {
		if err := r.Opt.Store.Append(rec); err != nil {
			return g, rec, err
		}
	}
	return g, rec, nil
}

// Record builds the history record of a finished game, including diplomat
// transcripts and lessons.
func (r *Roster) Record(g *engine.Game, seats []engine.Bot) *history.Record {
	rec := history.FromGame(g, Seats(g))
	rec.Extra = map[string]float64{}
	for i, b := range seats {
		a, ok := b.(*diplomat.Agent)
		if !ok {
			continue
		}
		rec.Turns = append(rec.Turns, a.Turns...)
		rec.Extra[fmt.Sprintf("seat%d_llm_errors", i)] = float64(a.Errors)
		rec.Extra[fmt.Sprintf("seat%d_fallback_turns", i)] = float64(a.FallbackTurns)
		lesson := a.Lesson(g)
		if rf, ok := a.Brain.(diplomat.Reflector); ok && r.Opt.Reflect {
			if s, err := rf.Reflect(a.Summary(g)); err == nil && s != "" {
				lesson = strings.TrimSpace(lesson + " | " + s)
			}
		}
		if lesson != "" {
			rec.Reflections[a.ID] = lesson
		}
		if sa, ok := a.Brain.(diplomat.SelfAuthor); ok && a.SelfMade && r.Opt.Reflect {
			s, err := sa.Rewrite(a.ID, a.Summary(g)+"\nLesson: "+lesson, a.Identity)
			if err == nil && s != "" {
				if rec.Identities == nil {
					rec.Identities = map[string]string{}
				}
				rec.Identities[a.ID] = s
			}
		}
	}
	return rec
}
