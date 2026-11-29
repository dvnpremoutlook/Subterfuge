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
	"tidebound/history"
	"tidebound/rl"
)

func TestScriptedDiplomatsTalkAndRecord(t *testing.T) {
	store, _ := history.Open("")
	r := New(Options{Store: store})
	names := []string{"dip-loyal", "dip-opportunist", "dip-paranoid", "dip-strategist", "greedy", "greedy-aggro"}
	pacts, msgs := 0, 0
	for seed := int64(1); seed <= 6; seed++ {
		g, rec, err := r.Play(names, seed, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if g.Result == nil {
			t.Fatal("game did not finish")
		}
		for _, k := range rec.Pacts {
			if k.Status != engine.PactProposed && k.Status != engine.PactRejected && k.Status != engine.PactExpired {
				pacts++
			}
		}
		msgs += len(rec.Messages)
		if len(rec.Turns) == 0 {
			t.Fatal("no diplomacy turns recorded")
		}
	}
	if pacts == 0 || msgs == 0 {
		t.Fatalf("diplomats made %d pacts and %d messages in 6 games", pacts, msgs)
	}
	p := store.Profile("dip-loyal")
	if p.Games != 6 || p.Broken != 0 {
		t.Fatalf("loyal profile %+v", p)
	}
	if store.Profile("greedy").Games != 6 {
		t.Fatal("bots should be profiled too")
	}
	if len(store.Lessons("dip-opportunist", 3)) == 0 {
		t.Fatal("no lessons stored")
	}
}

func TestDeterministicScripted(t *testing.T) {
	names := []string{"dip-opportunist", "dip-loyal", "greedy", "random"}
	a, _, _ := New(Options{}).Play(names, 3, nil, 0)
	b, _, _ := New(Options{}).Play(names, 3, nil, 0)
	if len(a.Events) != len(b.Events) || a.Result.Winner != b.Result.Winner {
		t.Fatal("scripted diplomats are not deterministic")
	}
}

// fakeLLM answers like an OpenAI-compatible server running a tool-using
// model: first a forecast_attack call, then submit_decision.
func fakeLLM(t *testing.T, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Tools []any `json:"tools"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("bad request: %v", err)
		}
		last := req.Messages[len(req.Messages)-1]
		var call map[string]any
		if last.Role == "tool" {
			call = map[string]any{"id": "c2", "type": "function", "function": map[string]any{
				"name": "submit_decision", "arguments": `{"messages":[{"to":-1,"text":"hello from the model"}],` +
					`"stance":"aggressive","notes":"plan: hit the leader"}`}}
		} else if len(req.Tools) == 0 { // reflection
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
				"message": map[string]any{"content": "Trust no opportunist."}}}})
			return
		} else {
			if !strings.Contains(last.Content, "untrusted") {
				t.Errorf("situation not marked untrusted")
			}
			call = map[string]any{"id": "c1", "type": "function", "function": map[string]any{
				"name": "forecast_attack", "arguments": `{"src":0,"target":1,"crew":10}`}}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": "", "tool_calls": []any{call}}}},
			"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 20,
				"prompt_tokens_details": map[string]any{"cached_tokens": 40}}})
	}))
}

func TestLLMBrainToolLoop(t *testing.T) {
	var calls atomic.Int32
	srv := fakeLLM(t, &calls)
	defer srv.Close()
	store, _ := history.Open("")
	r := New(Options{Store: store, Reflect: true, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	g, rec, err := r.Play([]string{"llm-strategist", "greedy", "greedy"}, 2, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, m := range g.Messages {
		if m.From == 0 && m.Text == "hello from the model" {
			said = true
		}
	}
	if !said || calls.Load() < 3 {
		t.Fatalf("model message delivered=%v, calls=%d", said, calls.Load())
	}
	if rec.Extra["seat0_llm_errors"] != 0 {
		t.Fatalf("errors: %v", rec.Extra)
	}
	if !strings.Contains(rec.Reflections["llm-strategist"], "Trust no opportunist.") {
		t.Fatalf("reflection missing: %q", rec.Reflections["llm-strategist"])
	}
	if len(rec.Turns) == 0 || len(rec.Turns[0].Prompt) == 0 {
		t.Fatal("LLM transcript not recorded")
	}
	if u := rec.Turns[0]; u.Requests != 2 || u.PromptTokens != 200 || u.CompletionTokens != 40 || u.CachedTokens != 80 {
		t.Fatalf("token usage not summed over the turn's requests: %+v", u)
	}
}

func TestLLMDownFallsBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "overloaded", 503)
	}))
	defer srv.Close()
	r := New(Options{LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL = srv.URL + "/v1"
		return l
	}})
	g, rec, err := r.Play([]string{"llm-loyal", "dip-opportunist", "greedy"}, 5, nil, 0)
	if err != nil || g.Result == nil {
		t.Fatal("game must finish without the LLM", err)
	}
	if rec.Extra["seat0_fallback_turns"] == 0 {
		t.Fatalf("expected fallback turns: %v", rec.Extra)
	}
}

// Versioned seats: @base switches the loaded adapter off, other versions on;
// only the RL version learns.
func TestVersionedSeats(t *testing.T) {
	r := New(Options{LoraLoaded: true, RL: &rl.Config{}, RLVersion: "v2"})
	scale := func(name string) (float64, bool) {
		b, err := r.Bot(name)
		if err != nil {
			t.Fatal(err)
		}
		a := b.(*diplomat.Agent)
		if a.ID != name {
			t.Fatalf("identity %q, want %q", a.ID, name)
		}
		switch br := a.Brain.(type) {
		case *rl.Brain:
			return *br.LLM.LoraScale, true
		case *diplomat.LLM:
			return *br.LoraScale, false
		}
		t.Fatalf("unexpected brain %T", a.Brain)
		return 0, false
	}
	if s, learns := scale("llm-strategist@base"); s != 0 || learns {
		t.Fatalf("@base: scale %v learns %v", s, learns)
	}
	if s, learns := scale("llm-strategist@v2"); s != 1 || !learns {
		t.Fatalf("@v2: scale %v learns %v", s, learns)
	}
	if s, learns := scale("llm-loyal@v1"); s != 1 || learns {
		t.Fatalf("@v1 (not the RL version): scale %v learns %v", s, learns)
	}
	if _, err := r.Bot("dip-loyal@v1"); err == nil {
		t.Fatal("scripted seats must not take a version")
	}
	if b := r.StandIn("llm-opportunist@v3"); b.(*diplomat.Agent).ID != "dip-opportunist" {
		t.Fatal("stand-in for an LLM seat should be its scripted persona")
	}
}
