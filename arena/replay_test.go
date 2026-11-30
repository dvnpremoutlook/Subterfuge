package arena

import (
	"encoding/json"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
)

// TestReplayMatchesOriginal plays games with every kind of seat while
// recording orders, then replays each from the order log alone (seed,
// config, names) and requires the same result, events, messages and pacts.
func TestReplayMatchesOriginal(t *testing.T) {
	var calls atomic.Int32
	srv := fakeLLM(t, &calls)
	defer srv.Close()
	var saw atomic.Bool
	self := selfModel(t, &saw)
	defer self.Close()
	cases := []struct {
		name  string
		seats []string
		url   string
	}{
		{"bots", []string{"greedy", "greedy-aggro", "greedy-miner", "random", "passive", "greedy"}, ""},
		{"scripted diplomats", []string{"dip-strategist", "dip-opportunist", "dip-loyal", "dip-paranoid", "greedy", "tuned"}, ""},
		{"llm persona", []string{"llm-strategist", "dip-opportunist", "greedy"}, srv.URL},
		{"ten agents", AgentNames(), self.URL},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opt := Options{Tactics: learner.NewTrainer(learner.TacticsSpec(), nil, learner.Config{}),
				Diplomacy: learner.NewTrainer(diplomat.DiplomacySpec(), nil, learner.Config{}), Voice: c.url == self.URL}
			if c.url != "" {
				url := c.url
				opt.LLM = func(p string) *diplomat.LLM {
					l := diplomat.NewLLM(p)
					l.URL, l.Timeout = url+"/v1", 5*time.Second
					return l
				}
			}
			cfg := engine.DefaultConfig()
			cfg.MaxHours = 200
			g, _, err := New(opt).Setup(c.seats, int64(40+i), cfg)
			if err != nil {
				t.Fatal(err)
			}
			g.RecordOrders = true
			g.Run()
			if len(g.OrderLog) == 0 {
				t.Fatal("no orders recorded")
			}
			// round-trip the log through JSON, as the database stores it
			raw, _ := json.Marshal(g.OrderLog)
			var log []engine.OrderRec
			if err := json.Unmarshal(raw, &log); err != nil {
				t.Fatal(err)
			}
			rcfg := *g.Cfg
			r := engine.NewReplay(g.Seed, &rcfg, c.seats, log)
			r.Run()
			if !reflect.DeepEqual(g.Result, r.Result) {
				t.Fatalf("result differs:\n orig   %+v\n replay %+v", g.Result, r.Result)
			}
			ev := func(gg *engine.Game) string { b, _ := json.Marshal(gg.Events); return string(b) }
			if ev(g) != ev(r) {
				a, b := g.Events, r.Events
				for k := 0; k < len(a) && k < len(b); k++ {
					if !reflect.DeepEqual(a[k], b[k]) {
						t.Fatalf("event %d differs (of %d / %d):\n orig   %v\n replay %v", k, len(a), len(b), a[k], b[k])
					}
				}
				t.Fatalf("event count differs: %d vs %d", len(a), len(b))
			}
			js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
			if js(g.Messages) != js(r.Messages) || js(g.Pacts) != js(r.Pacts) {
				t.Fatal("messages or pacts differ")
			}
			t.Logf("%d orders, %d KB JSON, %d events, result %+v", len(log), len(raw)/1024, len(g.Events), g.Result.Reason)
		})
	}
}
