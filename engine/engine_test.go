package engine

import (
	"math"
	"math/rand"
	"reflect"
	"testing"
)

// idle is a minimal in-package bot (the bots package imports engine).
type idle struct{ rng *rand.Rand }

func (b *idle) Setup(_ int, r *rand.Rand, _ *Config) { b.rng = r }
func (*idle) FirstCheckin() float64                  { return 0 }
func (*idle) NextCheckin(float64) float64            { return 4 }
func (*idle) ChooseHire(o []string) string           { return o[0] }

// Act sends half the crew of a random own port to a random port.
func (b *idle) Act(obs *Observation, o *Orders) {
	mine := obs.Mine()
	if len(mine) == 0 {
		return
	}
	src := mine[b.rng.Intn(len(mine))]
	dst := obs.Ports[b.rng.Intn(len(obs.Ports))]
	if dst.ID != src.ID && src.Crew > 2 {
		o.Launch(src.ID, dst.ID, src.Crew/2, nil, false)
	}
}

func seats(n int) []Bot {
	var out []Bot
	for i := 0; i < n; i++ {
		out = append(out, &idle{})
	}
	return out
}

// covers: R-TIME-2
func TestDeterminism(t *testing.T) {
	run := func() (*Result, int) {
		g := New(seats(4), 42, nil, nil)
		r := g.Run()
		return r, len(g.Events)
	}
	r1, n1 := run()
	r2, n2 := run()
	if !reflect.DeepEqual(r1, r2) || n1 != n2 {
		t.Fatalf("same seed gave different games: %+v (%d events) vs %+v (%d events)", r1, n1, r2, n2)
	}
}

// covers: R-MAP-1, R-MAP-2, R-MAP-3
func TestMapGeneration(t *testing.T) {
	cfg := DefaultConfig()
	n := 6
	g := New(seats(n), 7, cfg, nil)
	side := math.Sqrt(cfg.AreaPerPlayer * float64(n))
	if g.W != side || g.H != side {
		t.Fatalf("map %vx%v, want %v square", g.W, g.H, side)
	}
	if want := n*cfg.StartPorts + n*cfg.DormantPerPlayer; len(g.Ports) != want {
		t.Fatalf("%d ports, want %d", len(g.Ports), want)
	}
	for p := 0; p < n; p++ {
		own := g.Owned(p)
		if len(own) != cfg.StartPorts {
			t.Fatalf("player %d has %d ports", p, len(own))
		}
		garrisons, commodore := 0, 0
		for k, o := range own {
			if o.Kind != cfg.StartKinds[k] {
				t.Errorf("player %d port %d kind %s, want %s", p, k, o.Kind, cfg.StartKinds[k])
			}
			if o.Shield != g.MaxShield(o) {
				t.Errorf("start port %d shield %v, want full %v", o.ID, o.Shield, g.MaxShield(o))
			}
			if o.Crew == cfg.StartCrew {
				garrisons++
			}
			if hasIn(o.Specs, p, SpCommodore) {
				commodore++
				if o.Crew != 0 {
					t.Errorf("commodore port has %d crew", o.Crew)
				}
			}
		}
		if garrisons != cfg.StartGarrisons || commodore != 1 {
			t.Errorf("player %d: %d garrisons, %d commodores", p, garrisons, commodore)
		}
	}
	for i, a := range g.Ports {
		if a.Owner == None && (a.Crew != 0 || a.Shield != 0) {
			t.Errorf("dormant port %d has crew %d shield %v", a.ID, a.Crew, a.Shield)
		}
		for _, b := range g.Ports[i+1:] {
			if d := g.PortDist(a.ID, b.ID); d < 4-1e-9 {
				t.Errorf("ports %d and %d only %.2f apart", a.ID, b.ID, d)
			}
		}
	}
	// wrapped distance takes the short way round
	if d := g.Dist(1, 1, g.W-1, g.H-1); math.Abs(d-math.Sqrt(8)) > 1e-9 {
		t.Errorf("wrapped distance %v, want %v", d, math.Sqrt(8))
	}
}

// covers: R-ELIM-3, R-ORE-2
func TestEliminationDropsOrdersAndRigCostSteps(t *testing.T) {
	g := New(seats(2), 1, nil, nil)
	src := g.Owned(1)[1]
	if g.OrderLaunch(1, src.ID, 5, g.Owned(0)[0].ID, None, nil, false) == 0 {
		t.Fatal("launch rejected")
	}
	g.eliminate(1, "test")
	if len(g.PendingFor(1)) != 0 {
		t.Fatal("eliminated player still has pending orders")
	}
	if g.OrderLaunch(1, src.ID, 5, g.Owned(0)[0].ID, None, nil, false) != 0 {
		t.Fatal("eliminated player could still order")
	}
	cfg := DefaultConfig()
	for n, want := range map[int]int{0: 50, 5: 300, 6: 350, 8: 450} {
		if got := cfg.RigCost(n); got != want {
			t.Errorf("RigCost(%d)=%d want %d", n, got, want)
		}
	}
}

func TestFullGameEnds(t *testing.T) {
	r := New(seats(4), 3, nil, nil).Run()
	if r.Hours > DefaultConfig().MaxHours+1 {
		t.Fatalf("game ran %v h", r.Hours)
	}
}
