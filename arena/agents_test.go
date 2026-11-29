package arena

import (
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

// selfModel plays a self-made agent: it raises hostility toward player 1,
// lowers trust in player 2, and rewrites its identity after the game.
func selfModel(t *testing.T, sawSelf *atomic.Bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Role, Content string } `json:"messages"`
			Tools    []any                            `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		sys := req.Messages[0].Content
		if len(req.Tools) == 0 {
			text := "Trust nobody twice."
			if strings.Contains(sys, "description of who you are") {
				text = "I am a patient shark who keeps pacts until they stop paying."
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
			return
		}
		if strings.Contains(sys, "tactics network") && strings.Contains(sys, "Nobody yet") &&
			strings.Contains(sys, "at most 2 pacts") && strings.Contains(sys, "You are agent-") {
			sawSelf.Store(true)
		}
		if strings.Contains(string(body), `"targets"`) && strings.Contains(sys, "tactics network") {
			t.Errorf("self-made agents should not be offered targets")
		}
		call := map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "submit_decision",
			"arguments": `{"messages":[{"to":-1,"text":"who wants a deal?"}],"propose":[{"to":3,"hours":100}],"accept":[{"pact":1},{"pact":2},{"pact":3},{"pact":4},{"pact":5}],"relations":[{"player":1,"hostility":0.9},{"player":2,"trust":0.1,"fear":0.8}]}`}}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": "", "tool_calls": []any{call}}}}})
	}))
}

func TestSelfMadeAgentsLearn(t *testing.T) {
	var saw atomic.Bool
	srv := selfModel(t, &saw)
	defer srv.Close()
	tr := learner.NewTrainer(nil, learner.Config{})
	r := New(Options{Reflect: true, Trainer: tr, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	names := AgentNames()
	cfg := engine.DefaultConfig()
	cfg.MaxHours = 80
	g, seats, err := r.Setup(names, 4, cfg)
	if err != nil {
		t.Fatal(err)
	}
	g.Run()
	rec := r.Record(g, seats)
	if !saw.Load() {
		t.Fatal("self-made prompt (with the blank identity) never sent")
	}
	a0 := seats[0].(*diplomat.Agent)
	if rel := a0.Relation(1); rel == nil || rel.Hostility != 0.9 {
		t.Fatalf("hostility toward P1 not applied: %+v", rel)
	}
	if rel := a0.Relation(2); rel.Trust != 0.1 || rel.Fear != 0.8 {
		t.Fatalf("trust/fear toward P2 not applied: %+v", rel)
	}
	if got := rec.Identities["agent-1"]; !strings.Contains(got, "patient shark") {
		t.Fatalf("identity not rewritten: %q", got)
	}
	m, net := r.Learn(g, seats)
	if net == nil || net.Version != 1 {
		t.Fatalf("updated net not returned")
	}
	if m == nil || m.Seats != 10 || m.Version != 1 || m.Steps["attack"] == 0 {
		t.Fatalf("learn metrics: %+v", m)
	}
	for p := range g.Players { // R-PACT-5 holds in a real game where everyone accepts everything
		n := 0
		for _, k := range g.Pacts {
			if k.Status == engine.PactActive && k.Party(p) {
				n++
			}
		}
		if n > 2 {
			t.Fatalf("player %d ended in %d active pacts", p, n)
		}
	}
	if strings.Contains(string(rec.Turns[len(rec.Turns)-1].Prompt), "h0 P") {
		t.Fatal("chat lines still name players by P-number")
	}
	if Kind("agent-3") != "llm" || IsAgent("agent-11") || IsAgent("agent-x") {
		t.Fatal("agent seat names misclassified")
	}
}
