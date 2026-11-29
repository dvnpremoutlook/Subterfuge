package diplomat

import (
	"strings"
	"testing"

	"tidebound/bots"
	"tidebound/engine"
	"tidebound/history"
)

// recorder is a brain that records every situation it is shown.
type recorder struct{ seen []*Situation }

func (r *recorder) Name() string { return "recorder" }
func (r *recorder) Decide(s *Situation) (*Decision, *history.Turn, error) {
	r.seen = append(r.seen, s)
	return &Decision{}, nil, nil
}

// Broadcasts wait for the routine turn but are not lost; a message addressed
// to the agent gets an early turn.
func TestTurnGatingAndUnread(t *testing.T) {
	brain := &recorder{}
	a := NewAgent("x", "loyal", brain, nil, nil, nil)
	a.TalkEveryH, a.MinGapH = 6, 2
	l := engine.Layout{W: 100, H: 100, Ports: []engine.PortLayout{
		{X: 10, Y: 10, Kind: engine.Reactor, Owner: 0},
		{X: 90, Y: 90, Kind: engine.Reactor, Owner: 1},
		{X: 50, Y: 90, Kind: engine.Reactor, Owner: 2},
	}}
	cfg := engine.DefaultConfig()
	cfg.Wrap, cfg.FirstHireH = false, 1e9
	g := engine.NewFromLayout([]engine.Bot{a, bots.NewPassive(), bots.NewPassive()}, 1, cfg, nil, l)
	runTo := func(h float64) {
		for g.T < h {
			g.Step()
		}
	}
	runTo(0.5) // first turn at t=0
	if len(brain.seen) != 1 {
		t.Fatalf("turns at start: %d", len(brain.seen))
	}
	g.OrderSay(1, engine.None, "everyone: hello")
	runTo(5.5)
	if len(brain.seen) != 1 {
		t.Fatalf("a broadcast forced an early turn (%d turns)", len(brain.seen))
	}
	runTo(12)
	if len(brain.seen) < 2 || !strings.Contains(strings.Join(brain.seen[1].NewMessages, "|"), "everyone: hello") {
		t.Fatalf("broadcast lost: turns %d", len(brain.seen))
	}
	n := len(brain.seen)
	at := g.T
	g.OrderSay(2, 0, "you, specifically")
	for len(brain.seen) == n && g.T < at+5.5 {
		g.Step()
	}
	if len(brain.seen) == n || g.T-at > 5.5 {
		t.Fatal("a direct message did not get an early turn")
	}
	last := brain.seen[len(brain.seen)-1]
	if got := strings.Join(last.NewMessages, "|"); !strings.Contains(got, "P2 → you: you, specifically") {
		t.Fatalf("direct message line: %q", got)
	}
	if last.TextLeft != cfg.MessageBudget {
		t.Fatalf("texts left %d", last.TextLeft)
	}
}
