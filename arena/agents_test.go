package arena

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/learner"
)

// selfModel answers as an LLM voice (and rewrites identities after a game).
func selfModel(t *testing.T, sawVoice *atomic.Bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Role, Content string } `json:"messages"`
			Tools    []any                            `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		sys := req.Messages[0].Content
		text := "Trust nobody twice."
		switch {
		case strings.Contains(sys, "description of who you are"):
			text = "I am a patient shark who keeps pacts until they stop paying."
		case strings.Contains(sys, "voice of decisions"):
			sawVoice.Store(true)
			if len(req.Tools) > 0 {
				t.Errorf("the voice should not be offered tools")
			}
			text = `{"messages":[{"to":-1,"text":"who wants a deal?"}]}`
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}},
			"usage": map[string]any{"prompt_tokens": 500, "completion_tokens": 30}})
	}))
}

func trainers() (*learner.Trainer, *learner.Trainer) {
	return learner.NewTrainer(learner.TacticsSpec(), nil, learner.Config{}),
		learner.NewTrainer(diplomat.DiplomacySpec(), nil, learner.Config{})
}

func TestAgentsPlayBothNetworksWithAVoice(t *testing.T) {
	var saw atomic.Bool
	srv := selfModel(t, &saw)
	defer srv.Close()
	tac, dip := trainers()
	r := New(Options{Reflect: true, Tactics: tac, Diplomacy: dip, Voice: true, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 100
	g, seats, err := r.Setup(AgentNames(), 4, cfg)
	if err != nil {
		t.Fatal(err)
	}
	g.Run()
	rec := r.Record(g, seats)
	if !saw.Load() {
		t.Fatal("the voice was never asked to talk")
	}
	said, pactActions := false, 0
	for _, m := range g.Messages {
		said = said || m.Text == "who wants a deal?"
		if m.Kind != engine.MsgText {
			pactActions++
		}
	}
	if !said || pactActions == 0 {
		t.Fatalf("voice messages delivered=%v, pact actions=%d", said, pactActions)
	}
	a0 := seats[0].(*diplomat.Agent)
	if rel := a0.Relation(1); rel == nil || rel.Trust == 0.5 && rel.Fear == 0.5 {
		t.Fatalf("the diplomacy network did not set relations: %+v", rel)
	}
	if got := rec.Identities["agent-1"]; !strings.Contains(got, "patient shark") {
		t.Fatalf("identity not rewritten: %q", got)
	}
	ups := r.Learn(g, seats)
	if len(ups) != 2 || ups[0].Metrics.Model != "tactics" || ups[1].Metrics.Model != "diplomacy" {
		t.Fatalf("updates: %+v", ups)
	}
	for _, u := range ups {
		if u.Metrics.Seats != 10 || u.Net.Version != 1 {
			t.Fatalf("%s update: %+v", u.Metrics.Model, u.Metrics)
		}
	}
	if s := ups[1].Metrics.Steps; s["stance"] == 0 || s["propose"] == 0 {
		t.Fatalf("diplomacy decisions missing: %v", s)
	}
	if AgentPersona("agent-1") != "loyal" || AgentPersona("agent-4") != "strategist" || AgentPersona("agent-5") != "loyal" {
		t.Fatal("personas not assigned by agent number")
	}
	if Kind("agent-3") != "llm" || IsAgent("agent-11") || IsAgent("agent-x") {
		t.Fatal("agent seat names misclassified")
	}
}

func TestAgentsWithoutVoiceNeedNoLLM(t *testing.T) {
	tac, dip := trainers()
	r := New(Options{Tactics: tac, Diplomacy: dip, LLM: func(string) *diplomat.LLM {
		t.Fatal("no LLM should be built without a voice")
		return nil
	}})
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	g, seats, err := r.Setup(AgentNames(), 6, cfg)
	if err != nil {
		t.Fatal(err)
	}
	g.Run()
	for _, m := range g.Messages {
		if m.Kind == engine.MsgText {
			t.Fatalf("text without a voice: %+v", m)
		}
	}
	if len(r.Learn(g, seats)) != 2 {
		t.Fatal("expected updates for both models")
	}
}

func TestSelfPlayTrainsAndEvaluates(t *testing.T) {
	tac, dip := trainers()
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 120
	var updates, games int
	var eval map[string]float64
	start := time.Now()
	sp := &SelfPlay{Games: 16, Batch: 8, Parallel: 4, LeagueEvery: 1, EvalEvery: 2, EvalGames: 4, Seed: 3, Cfg: cfg,
		OnUpdate: func(u []Update, e map[string]float64) error {
			updates++
			if len(u) != 2 || u[0].Net.Version != updates || u[1].Net.Version != updates {
				t.Fatalf("update %d: %+v", updates, u)
			}
			if e != nil {
				eval = e
			}
			return nil
		},
		OnGame: func(n int) error { games = n; return nil }}
	if err := sp.Run(context.Background(), tac, dip); err != nil {
		t.Fatal(err)
	}
	if updates != 2 || games != 16 {
		t.Fatalf("%d updates, %d games", updates, games)
	}
	for _, k := range []string{"win_vs_start", "score_vs_start", "win_vs_past", "score_vs_past", "pacts_per_game"} {
		if _, ok := eval[k]; !ok {
			t.Fatalf("evaluation missing %s: %v", k, eval)
		}
	}
	t.Logf("%d games of %.0f h in %v; eval %v", games, cfg.MaxHours, time.Since(start).Round(time.Millisecond), eval)
}
