package policy

import (
	"math/rand"
	"reflect"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
)

// hintLearner always takes the option its head's hint marks.
type hintLearner struct{ picks map[Head]int }

func (h *hintLearner) Pick(head Head, opts [][]float64) int {
	k := map[Head]int{HeadAttack: 11, HeadRig: 4, HeadHire: 2, HeadEscort: 3, HeadPlace: 3}[head]
	if h.picks == nil {
		h.picks = map[Head]int{}
	}
	h.picks[head]++
	for i, o := range opts {
		if o[k] == 1 {
			return i
		}
	}
	return len(opts) - 1
}

type specGame struct {
	res       *engine.Result
	stats     []Stats
	aboard    map[string]int // specialist kinds seen aboard learner ships (ship-ticks)
	commodore int            // ticks a learner Commodore was aboard
	escortN   int
}

func playSpecs(t *testing.T, seed int64) specGame {
	t.Helper()
	var pols []*Policy
	var ls []*hintLearner
	var seats []engine.Bot
	for i := 0; i < 4; i++ {
		l := &hintLearner{}
		p := New(DefaultGenome())
		p.Learner = l
		pols, ls = append(pols, p), append(ls, l)
		seats = append(seats, p)
	}
	seats = append(seats, bots.NewGreedy(), bots.NewAggro())
	g := engine.New(seats, seed, nil, nil)
	out := specGame{aboard: map[string]int{}}
	for g.Result == nil {
		g.Step()
		for _, s := range g.Ships {
			if s.Owner >= 4 {
				continue
			}
			for _, x := range s.Specs {
				if x.Kind == engine.SpCommodore {
					out.commodore++
				}
				out.aboard[x.Kind]++
			}
		}
	}
	out.res = g.Result
	for i, p := range pols {
		out.stats = append(out.stats, p.Stats)
		out.escortN += ls[i].picks[HeadEscort]
	}
	return out
}

// Learned tactics take specialists along (never the Commodore), and
// identical seeds give identical games.
func TestSpecialistsTravel(t *testing.T) {
	launched, withSpecs, attacks, escort, pkgs, placed := 0, 0, 0, 0, 0, 0
	aboard := map[string]int{}
	for seed := int64(1); seed <= 6; seed++ {
		a := playSpecs(t, seed)
		if a.commodore > 0 {
			t.Fatalf("seed %d: a Commodore sailed", seed)
		}
		for _, s := range a.stats {
			launched += s.SpecsLaunched
			withSpecs += s.AttacksWithSpecs
			attacks += s.Attacks
			pkgs += s.PackageAttacks
			placed += s.Placements
		}
		for k, n := range a.aboard {
			aboard[k] += n
		}
		escort += a.escortN
		if seed <= 2 {
			b := playSpecs(t, seed)
			if !reflect.DeepEqual(a.res, b.res) || !reflect.DeepEqual(a.stats, b.stats) {
				t.Fatalf("seed %d: same seed, different game", seed)
			}
		}
	}
	t.Logf("escort decisions %d, specialists launched %d, attacks %d (%d with specialists, %d planned packages), %d placed, aboard %v",
		escort, launched, attacks, withSpecs, pkgs, placed, aboard)
	if escort == 0 || launched == 0 || withSpecs == 0 || len(aboard) == 0 || pkgs == 0 || placed == 0 {
		t.Fatal("specialists never left port")
	}
}

func TestEscortHint(t *testing.T) {
	cases := []struct {
		kind           string
		launch, margin int
		crew           int
		destFit        bool
		srcFit         bool
		srcThreat      int
		same           int
		want           bool
	}{
		{engine.SpGunner, launchAttackPlayer, 5, 30, false, true, 0, 0, true},
		{engine.SpGunner, launchAttackPlayer, 5, 30, false, true, 20, 0, false}, // home under attack
		{engine.SpGunner, launchAttackPlayer, 5, 4, false, true, 0, 0, false},   // tiny raid
		{engine.SpBreacher, launchAttackPlayer, 0, 20, true, true, 0, 0, true},
		{engine.SpBreacher, launchAttackDormant, 0, 20, false, true, 0, 0, false},
		{engine.SpBreacher, launchAttackPlayer, 0, 20, true, true, 0, 1, false}, // one is enough
		{engine.SpGunner, launchReinforce, 0, 20, true, true, 0, 0, true},       // to a port under attack
		{engine.SpWindcaller, launchAttackDormant, 0, 20, true, true, 0, 0, true},
		{engine.SpCourier, launchReinforce, 0, 20, true, true, 0, 0, true},
		{engine.SpAssayer, launchRelocate, 0, 0, true, false, 0, 0, true},
		{engine.SpAssayer, launchRelocate, 0, 0, true, true, 0, 0, false}, // already working
		{engine.SpQuartermaster, launchAttackPlayer, 10, 40, false, true, 0, 0, false},
		{engine.SpMason, launchAttackPlayer, 10, 40, false, true, 0, 0, false},
	}
	for _, c := range cases {
		if got := escortHint(c.kind, c.launch, c.margin, c.crew, c.destFit, c.srcFit, c.srcThreat, c.same); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestRolesCoverHireable(t *testing.T) {
	for _, k := range engine.Hireable() {
		if RoleOf(k) == "" {
			t.Errorf("%s has no role", k)
		}
	}
	if len(EscortFeatureNames) != FeatureCount(HeadEscort) || len(escortIdx) != len(EscortFeatureNames) {
		t.Fatal("escort features")
	}
}

func TestContextHire(t *testing.T) {
	p := New(DefaultGenome())
	p.rng = rand.New(rand.NewSource(1))
	v := hireView{owned: map[string]int{}}
	if got := p.contextHire([]string{engine.SpAssayer, engine.SpShipwright}, v); got != "" {
		t.Fatalf("no rigs or shipyards: hired %s", got)
	}
	v.rigs = 2
	if got := p.contextHire([]string{engine.SpAssayer, engine.SpCartographer}, v); got != engine.SpAssayer {
		t.Fatalf("with rigs: hired %q", got)
	}
	v.owned[engine.SpCartographer] = 1
	if v.canWork(engine.SpCartographer) {
		t.Fatal("a second global non-stacking copy should not count as working")
	}
	v.threat = 40
	if got := p.contextHire([]string{engine.SpLookout, engine.SpGunner}, v); got != engine.SpGunner {
		t.Fatalf("under attack: hired %q", got)
	}
}

// reserveLearner takes an attack that commits the reserve whenever one is
// offered (else the hint), and checks every such option.
type reserveLearner struct {
	hintLearner
	t       *testing.T
	offered int
}

func (r *reserveLearner) Pick(head Head, opts [][]float64) int {
	if head == HeadAttack {
		for i, o := range opts {
			if o[fReserve] > 0 {
				r.offered++
				if o[11] != 0 {
					r.t.Fatal("the hint marked an attack that commits the reserve")
				}
				return i
			}
		}
	}
	return r.hintLearner.Pick(head, opts)
}

// Attacks that commit the reserve are offered only to learned tactics, are
// never the hint, and launch; with NoReserve none are offered. A player that
// always takes its hint plays the same game either way.
func TestReserveAttacks(t *testing.T) {
	play := func(seed int64, mk func() Learner, noRes bool) (*engine.Game, []*Policy) {
		var pols []*Policy
		var seats []engine.Bot
		for i := 0; i < 4; i++ {
			p := New(DefaultGenome())
			p.Learner, p.NoReserve = mk(), noRes
			pols = append(pols, p)
			seats = append(seats, p)
		}
		seats = append(seats, bots.NewGreedy(), bots.NewAggro())
		g := engine.New(seats, seed, nil, nil)
		g.Run()
		return g, pols
	}
	offered, launched := 0, 0
	for seed := int64(1); seed <= 4; seed++ {
		_, pols := play(seed, func() Learner { return &reserveLearner{t: t} }, false)
		for _, p := range pols {
			offered += p.Stats.ReserveOffered
			launched += p.Stats.ReserveAttacks
			if p.Stats.ReserveAttacks > p.Stats.ReserveOffered {
				t.Fatal("more reserve attacks than offers")
			}
		}
		_, pols = play(seed, func() Learner { return &reserveLearner{t: t} }, true)
		for _, p := range pols {
			if p.Stats.ReserveOffered != 0 {
				t.Fatal("NoReserve offered a reserve attack")
			}
		}
		a, _ := play(seed, func() Learner { return &hintLearner{} }, false)
		b, _ := play(seed, func() Learner { return &hintLearner{} }, true)
		if !reflect.DeepEqual(a.Result, b.Result) {
			t.Fatalf("seed %d: the hint plays differently with reserve options", seed)
		}
	}
	if offered == 0 || launched == 0 {
		t.Fatalf("reserve attacks: %d offered, %d launched", offered, launched)
	}
	t.Logf("reserve attacks: %d offered, %d launched in 4 games", offered, launched)
}
