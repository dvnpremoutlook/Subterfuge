package engine

import (
	"encoding/json"
	"reflect"
	"testing"
)

func fingerprint(g *Game) string {
	b, _ := json.Marshal(struct {
		O *Observation
		P []*Pact
		Q []pendingLaunch
	}{g.Observe(None), g.Pacts, g.PendingFor(0)})
	return string(b)
}

// A clone runs to the end without touching the original, and cloning does
// not perturb the original's own future (determinism holds).
func TestCloneIsIndependent(t *testing.T) {
	ref := New(seats(4), 9, nil, nil)
	ref.Run()

	g := New(seats(4), 9, nil, nil)
	for g.T < 100 {
		g.Step()
	}
	g.OrderPropose(0, 1, 50, "hi")
	before := fingerprint(g)
	c := g.Clone(123, seats(4))
	if fingerprint(c) == "" || c.T != g.T || len(c.Ports) != len(g.Ports) || len(c.Pacts) != len(g.Pacts) {
		t.Fatal("clone does not match the original's state")
	}
	c.OrderAccept(1, 1, "ok") // mutate the clone's pact
	c.Run()
	if c.Result == nil {
		t.Fatal("clone did not finish")
	}
	if after := fingerprint(g); after != before {
		t.Fatal("running the clone changed the original")
	}
	if g.Pacts[0].Status != PactProposed {
		t.Fatal("clone shares pacts with the original")
	}
	g.Run()
	if !reflect.DeepEqual(g.Result, ref.Result) {
		t.Fatalf("cloning perturbed the original: %+v vs %+v", g.Result, ref.Result)
	}
}
