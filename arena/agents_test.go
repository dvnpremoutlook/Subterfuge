package arena

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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

func trainers() map[string]*Brains { return NewAgentBrains(learner.Config{}) }

func TestAgentsPlayBothNetworksWithAVoice(t *testing.T) {
	var saw atomic.Bool
	srv := selfModel(t, &saw)
	defer srv.Close()
	r := New(Options{Reflect: true, Agents: trainers(), Voice: true, LLM: func(p string) *diplomat.LLM {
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
	if len(ups) != 20 { // each agent's own tactics and diplomacy
		t.Fatalf("%d updates, want 20", len(ups))
	}
	models := map[string]bool{}
	for _, u := range ups {
		models[u.Metrics.Model] = true
		if u.Metrics.Seats != 1 || u.Net.Version != 1 {
			t.Fatalf("%s update: %+v", u.Metrics.Model, u.Metrics)
		}
	}
	if !models["tactics/agent-1"] || !models["diplomacy/agent-10"] {
		t.Fatalf("models: %v", models)
	}
	for _, u := range ups {
		if u.Metrics.Model == "diplomacy/agent-2" && (u.Metrics.Steps["stance"] == 0 || u.Metrics.Steps["propose"] == 0) {
			t.Fatalf("diplomacy decisions missing: %v", u.Metrics.Steps)
		}
	}
	if AgentPersona(nil, "agent-1") != diplomat.Undecided || AgentPersona(profiles{}, "agent-4") != diplomat.Undecided {
		t.Fatal("an agent with no history should have no persona yet")
	}
	if Kind("agent-3") != "llm" || IsAgent("agent-11") || IsAgent("agent-x") {
		t.Fatal("agent seat names misclassified")
	}
}

func TestAgentsWithoutVoiceNeedNoLLM(t *testing.T) {
	r := New(Options{Agents: trainers(), LLM: func(string) *diplomat.LLM {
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
	if len(r.Learn(g, seats)) != 20 {
		t.Fatal("expected updates for every agent's two models")
	}
	// played close to their best (temperature below 1): nothing to learn from
	r.Opt.Temp = 0.3
	g, seats, _ = r.Setup(AgentNames(), 7, cfg)
	g.Run()
	if len(r.Learn(g, seats)) != 0 {
		t.Fatal("games played at low temperature should not train")
	}
}

func TestSelfPlayTrainsAndEvaluates(t *testing.T) {
	brains := trainers()
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 120
	var updates, games int
	var eval map[string]float64
	start := time.Now()
	sp := &SelfPlay{Games: 16, Batch: 8, Parallel: 4, LeagueEvery: 1, EvalEvery: 2, EvalGames: 4, Seed: 3, Cfg: cfg,
		OnUpdate: func(u []Update, e map[string]float64) error {
			updates++
			if len(u) != 20 || u[0].Net.Version != updates || u[19].Net.Version != updates {
				t.Fatalf("update %d: %d models", updates, len(u))
			}
			if e != nil {
				eval = e
			}
			return nil
		},
		OnGame: func(n int) error { games = n; return nil }}
	if err := sp.Run(context.Background(), brains); err != nil {
		t.Fatal(err)
	}
	if updates != 2 || games != 16 {
		t.Fatalf("%d updates, %d games", updates, games)
	}
	for _, k := range []string{"win_vs_start", "score_vs_start", "win_vs_past", "score_vs_past", "pacts_per_game", "agent_win/agent-3", "betray/agent-3", "games/agent-1", "win_vs_run_start", "spec_launch", "spec_lost/agent-2",
		"att_decisions", "att_options", "att_p_hint", "att_hint_taken", "att_p_noop"} {
		if _, ok := eval[k]; !ok {
			t.Fatalf("evaluation missing %s: %v", k, eval)
		}
	}
	t.Logf("%d games of %.0f h in %v; eval %v", games, cfg.MaxHours, time.Since(start).Round(time.Millisecond), eval)
}

// TestGuardRestores: when the agents fall clearly below the run's start, the
// run stops and every agent is back on its starting networks, as a new version.
func TestGuardRestores(t *testing.T) {
	brains := trainers()
	before := brains["agent-4"].Tactics.Snapshot()
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	var restored float64
	sp := &SelfPlay{Games: 16, Batch: 8, Parallel: 4, EvalEvery: 1, EvalGames: 2, Seed: 5, Cfg: cfg,
		GuardChecks: 1, GuardBelow: 1.01, GuardPairs: -1, // anything counts as worse; trust the checks
		OnUpdate: func(u []Update, e map[string]float64) error {
			if v, ok := e["guard_restored"]; ok {
				restored = v + 1
			}
			return nil
		}}
	err := sp.Run(context.Background(), brains)
	if !errors.Is(err, ErrRegressed) || restored != 1 {
		t.Fatalf("err %v, restored %v", err, restored)
	}
	after := brains["agent-4"].Tactics.Snapshot()
	if after.Version != 2 || after.Games != before.Games {
		t.Fatalf("restored version %d games %d", after.Version, after.Games)
	}
	for i := range before.Heads[0].Lin {
		if before.Heads[0].Lin[i] != after.Heads[0].Lin[i] {
			t.Fatal("weights not restored")
		}
	}
}

// TestGuardNeedsConfirmation: low checks alone don't stop a run when the
// paired benchmark finds no clear decline (here the networks have barely
// changed, so it can't).
func TestGuardNeedsConfirmation(t *testing.T) {
	brains := trainers()
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	cleared := 0
	sp := &SelfPlay{Games: 16, Batch: 8, Parallel: 4, EvalEvery: 1, EvalGames: 2, Seed: 6, Cfg: cfg,
		GuardChecks: 1, GuardBelow: 1.01, GuardPairs: 4,
		OnUpdate: func(u []Update, e map[string]float64) error {
			if _, ok := e["guard_cleared"]; ok {
				cleared++
			}
			return nil
		}}
	if err := sp.Run(context.Background(), brains); err != nil || cleared == 0 {
		t.Fatalf("err %v, cleared %d", err, cleared)
	}
}

// Recording a training game changes nothing in it, and the record rebuilds
// the game exactly (same final state).
func TestRecordAndRebuild(t *testing.T) {
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 120
	run := func(every int) ([]GameRecord, []float64) {
		var recs []GameRecord
		var hours []float64
		sp := &SelfPlay{Games: 8, Batch: 8, Parallel: 4, Seed: 21, Cfg: cfg, RecordEvery: every,
			OnRecord: func(r GameRecord) error { recs = append(recs, r); return nil },
			OnUpdate: func(u []Update, _ map[string]float64) error {
				for _, x := range u[0].Metrics.Rewards {
					hours = append(hours, x)
				}
				return nil
			}}
		if err := sp.Run(context.Background(), trainers()); err != nil {
			t.Fatal(err)
		}
		return recs, hours
	}
	recs, withRec := run(3)
	_, without := run(0)
	if !reflect.DeepEqual(withRec, without) {
		t.Fatal("recording changed the games")
	}
	if len(recs) != 3 || len(recs[0].Orders) == 0 {
		t.Fatalf("%d records", len(recs))
	}
	for _, r := range recs {
		g := r.Rebuild(r.Hours + 1)
		if g.StateHash() != r.Final {
			t.Fatalf("rebuild differs (seed %d)", r.Seed)
		}
		// stops at the first tick at or after hour 40, before anyone acts there
		if a, b := r.Rebuild(40), r.Rebuild(40); a.StateHash() != b.StateHash() || a.T < 40 || a.T >= 40+cfg.TickH {
			t.Fatal("mid-game rebuild not reproducible")
		}
	}
}
