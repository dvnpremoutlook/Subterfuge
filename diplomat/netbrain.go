package diplomat

import (
	"encoding/json"
	"math"

	"tidebound/engine"
	"tidebound/history"
	"tidebound/learner"
	"tidebound/policy"
)

// The diplomacy network's decision heads (indexes into DiplomacySpec).
const (
	HeadAnswer  = iota // each open offer: accept, reject or let it wait
	HeadPropose        // offer one pact (to whom, 48 h or 168 h) or none
	HeadPartner        // each active partner: keep, give notice or betray
	HeadStance         // each other player: how to regard them (sets the relations the tactics read)
	NumDipHeads
)

// DipHeadNames names the diplomacy heads.
var DipHeadNames = []string{"answer", "propose", "partner", "stance"}

// Stance is how an agent regards one player; it sets the relation values the
// tactics network reads.
type Stance struct {
	Name                   string
	Trust, Fear, Hostility float64
}

// Stances, in head option order.
var Stances = []Stance{
	{"friendly", 0.8, 0.1, 0.0},
	{"neutral", 0.5, 0.3, 0.2},
	{"wary", 0.3, 0.7, 0.2},
	{"hostile", 0.3, 0.4, 0.7},
	{"target", 0.1, 0.4, 1.0},
}

// playerFeatures describe the other player an option is about, plus my own
// situation and how I have behaved lately (my persona comes from that, not a
// label). Every head's options start with these.
var playerFeatures = []string{"bias", "ports_ratio", "their_ore/victory", "my_ore/victory", "their_rate/10",
	"travel/24", "partner", "proposed_by_me", "proposed_to_me", "incoming/50", "broke_with_me", "rep_known",
	"rep_betray", "rep_win", "ore_leader", "hour/max_h", "my_room/2", "their_ports/20", "my_threat/50",
	"my_partners/2", "me_known", "me_betray", "me_reliable", "me_accept"}

var (
	answerOpts  = []string{"accept", "reject", "wait"}
	partnerOpts = []string{"keep", "withdraw", "betray"}
)

func withOpts(extra ...string) []string {
	return append(append(append([]string(nil), playerFeatures...), extra...), "heuristic")
}

// DiplomacySpec is the diplomacy model.
func DiplomacySpec() learner.Spec {
	stance := []string{}
	for _, s := range Stances {
		stance = append(stance, "s_"+s.Name)
	}
	// Rev 1: the last four player features are the agent's own record
	// (me_known, me_betray, me_reliable, me_accept), no longer a persona label.
	// Rev 2: the value heads also read the player's situation (policy.StateNames).
	heads := []learner.HeadDef{
		{Name: "answer", Features: withOpts("o_accept", "o_reject", "o_wait", "hours/168")},
		{Name: "propose", Features: withOpts("o_none", "hours/168")},
		{Name: "partner", Features: withOpts("o_keep", "o_withdraw", "o_betray", "notice_given", "ends_in/48")},
		{Name: "stance", Features: withOpts(stance...)},
	}
	v1 := learner.Spec{Model: "diplomacy", Rev: 1, Init: map[string]float64{"heuristic": 3}, Heads: heads}
	return learner.Spec{Model: "diplomacy", Rev: 2, Init: map[string]float64{"heuristic": 3}, Heads: heads,
		State: policy.StateNames, Critic: policy.CriticNames, From: []learner.Spec{v1}}
}

// Picker chooses among options with one head (a *learner.Sampler).
type Picker interface {
	PickHead(h int, opts [][]float64) int
}

// statePicker is a Picker that also records the player's situation with each
// decision, for its value estimates (a *learner.Sampler).
type statePicker interface {
	PickHeadState(h int, opts [][]float64, state []float64) int
}

// pick asks the network's head h, with the situation when it records it.
func (b *NetBrain) pick(s *Situation, h int, opts [][]float64) int {
	if sp, ok := b.Net.(statePicker); ok && s.obs != nil {
		if b.stateObs != s.obs || b.state == nil {
			payoutH := 0.0
			if s.cfg != nil {
				payoutH = s.cfg.RigPayoutH
			}
			b.state, b.stateObs, b.picks = policy.CriticStateOf(s.obs, s.MaxH, s.VictoryOre, payoutH), s.obs, 0
		}
		st := policy.WithPick(b.state, b.picks)
		b.picks++
		return sp.PickHeadState(h, opts, st)
	}
	return b.Net.PickHead(h, opts)
}

// NetBrain is the diplomacy network as a brain. Its reference (the "hint")
// is the scripted persona the agent's own recent behaviour matches
// (PersonaOf; the strategist while it is still forming): a fresh network
// imitates it, and training moves away from it where that wins more. It makes every diplomatic decision; it writes no chat
// (an LLM voice can add that).
type NetBrain struct {
	Persona  string
	Net      Picker
	ref      *Scripted
	state    []float64 // the situation summary for value estimates (policy.CriticStateOf), for stateObs
	stateObs *engine.Observation
	picks    int // decisions recorded for stateObs so far
}

// NewNetBrain plays through the network with persona's choices as the hint.
func NewNetBrain(persona string, net Picker) *NetBrain {
	return &NetBrain{Persona: persona, Net: net, ref: NewScripted(HintPersona(persona), 0)}
}

func (b *NetBrain) Name() string { return "net-" + b.Persona }

// Seed reseeds the reference persona.
func (b *NetBrain) Seed(seed int64) { b.ref.Seed(seed) }

type features struct {
	s *Situation
}

func (f features) player(p *PlayerInfo) []float64 {
	s := f.s
	x := make([]float64, len(playerFeatures))
	x[0] = 1
	if p != nil {
		x[1] = math.Min(3, float64(p.Ports)/math.Max(1, float64(len(s.Ports))))
		x[2] = p.Ore / s.VictoryOre
		x[4] = float64(p.OreRate) / 10
		x[5] = 1
		if p.Distance >= 0 {
			x[5] = p.Distance / 24
		}
		x[6] = b2f(p.Relation == "partner")
		x[7] = b2f(p.Relation == "proposed_by_me")
		x[8] = b2f(p.Relation == "proposed_to_me")
		x[9] = float64(p.Incoming) / 50
		x[10] = math.Min(2, float64(p.BrokeWithMe))
		if p.Profile != nil && p.Profile.Games > 0 {
			x[11], x[12], x[13] = 1, p.Profile.BetrayRate, p.Profile.WinRate
		}
		lead := true
		for _, q := range s.Players {
			if q.ID != p.ID && q.Alive && q.Ore > p.Ore {
				lead = false
			}
		}
		x[14] = b2f(lead)
		x[17] = float64(p.Ports) / 20
	}
	x[3] = s.Ore / s.VictoryOre
	x[15] = s.T / math.Max(1, s.MaxH)
	if s.PactRoom >= 0 {
		x[16] = float64(s.PactRoom) / 2
	} else {
		x[16] = 1
	}
	threat := 0
	for _, t := range s.Threats {
		threat += t.Crew
	}
	x[18] = float64(threat) / 50
	x[19] = float64(len(s.Pacts)) / 2
	x[21], x[22], x[23] = 0.5, 0.5, 0.5
	if r := s.MyRep; r != nil && r.Games > 0 {
		x[20], x[21], x[22], x[23] = math.Min(1, float64(r.Games)/PersonaMinGames), r.BetrayRate, r.Reliability, AcceptRate(*r)
	}
	return x
}

// option is player features + head extras + the heuristic flag (last).
func option(base []float64, extras []float64, heuristic bool) []float64 {
	x := append(append(append([]float64(nil), base...), extras...), b2f(heuristic))
	return x
}

func b2f(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

func oneHot(n, i int, tail ...float64) []float64 {
	x := make([]float64, n)
	if i >= 0 && i < n {
		x[i] = 1
	}
	return append(x, tail...)
}

// Decide implements Brain.
func (b *NetBrain) Decide(s *Situation) (*Decision, *history.Turn, error) {
	ref, _, _ := b.ref.Decide(s) // the persona's choice, marked "heuristic" in the options
	if ref == nil {
		ref = &Decision{}
	}
	f := features{s: s}
	d := &Decision{}
	inPacts := func(list []PactReply, id int) bool {
		for _, r := range list {
			if r.Pact == id {
				return true
			}
		}
		return false
	}
	partnerPact := map[int]int{}
	for _, k := range s.Pacts {
		partnerPact[k.With] = k.ID
	}

	// 1) offers to me
	for _, k := range s.Proposals {
		base := f.player(s.Player(k.A))
		want := 2 // wait
		if inPacts(ref.Accept, k.ID) {
			want = 0
		} else if inPacts(ref.Reject, k.ID) {
			want = 1
		}
		var opts [][]float64
		for i := range answerOpts {
			opts = append(opts, option(base, oneHot(len(answerOpts), i, k.Hours/168), i == want))
		}
		switch b.pick(s, HeadAnswer, opts) {
		case 0:
			d.Accept = append(d.Accept, PactReply{Pact: k.ID})
		case 1:
			d.Reject = append(d.Reject, PactReply{Pact: k.ID})
		}
	}

	// 2) partners: keep, withdraw or betray
	betrayRef := map[int]bool{}
	for _, p := range ref.Betray {
		betrayRef[p] = true
	}
	for _, k := range s.Pacts {
		base := f.player(s.Player(k.With))
		want := 0
		if betrayRef[k.With] {
			want = 2
		} else if inPacts(ref.Withdraw, k.ID) {
			want = 1
		}
		var opts [][]float64
		for i := range partnerOpts {
			opts = append(opts, option(base, oneHot(len(partnerOpts), i, b2f(k.Notice), math.Max(0, k.EndsAt-s.T)/48), i == want))
		}
		switch b.pick(s, HeadPartner, opts) {
		case 1:
			if !k.Notice {
				d.Withdraw = append(d.Withdraw, PactReply{Pact: k.ID})
			}
		case 2:
			d.Betray = append(d.Betray, k.With)
		}
	}

	// 3) one new proposal (or none), only with room for another pact
	if s.PactRoom != 0 {
		refTo, refH := -1, 0.0
		if len(ref.Propose) > 0 {
			refTo, refH = ref.Propose[0].To, ref.Propose[0].Hours
		}
		type prop struct {
			to    int
			hours float64
		}
		var props []prop
		var opts [][]float64
		for _, p := range s.Players {
			if !p.Alive || p.Relation == "partner" || p.Relation == "proposed_by_me" {
				continue
			}
			for _, h := range []float64{48, 168} {
				match := p.ID == refTo && (h == 168) == (refH > 100)
				props = append(props, prop{p.ID, h})
				opts = append(opts, option(f.player(&p), []float64{0, h / 168}, match))
			}
		}
		opts = append(opts, option(f.player(nil), []float64{1, 0}, refTo < 0))
		if len(opts) > 1 {
			if i := b.pick(s, HeadPropose, opts); i >= 0 && i < len(props) {
				d.Propose = append(d.Propose, Proposal{To: props[i].to, Hours: math.Min(props[i].hours, s.MaxPactH)})
			}
		}
	}

	// 4) how to regard each player (the relations the tactics read)
	targetW := map[int]float64{}
	for _, t := range ref.Targets {
		targetW[t.Player] = t.Weight
	}
	betrayNow := map[int]bool{}
	for _, p := range d.Betray {
		betrayNow[p] = true
	}
	for i := range s.Players {
		p := &s.Players[i]
		if !p.Alive {
			continue
		}
		want := 1 // neutral
		w, hasW := targetW[p.ID]
		switch {
		case p.Relation == "partner" && !betrayRef[p.ID]:
			want = 0
		case hasW && w >= 3:
			want = 4
		case hasW && w > 1.2:
			want = 3
		case p.Profile != nil && p.Profile.Games > 0 && p.Profile.BetrayRate > 0.5, p.BrokeWithMe > 0:
			want = 2
		}
		base := f.player(p)
		var opts [][]float64
		for k := range Stances {
			opts = append(opts, option(base, oneHot(len(Stances), k), k == want))
		}
		st := Stances[max(0, b.pick(s, HeadStance, opts))]
		trust, fear, host := st.Trust, st.Fear, st.Hostility
		betray := betrayNow[p.ID]
		d.Relations = append(d.Relations, RelationUpdate{Player: p.ID, Trust: &trust, Fear: &fear, Hostility: &host,
			Betray: &betray})
	}

	turn := &history.Turn{Seat: s.Me, T: s.T, Brain: b.Name()}
	turn.Decision, _ = json.Marshal(d)
	return d, turn, nil
}
