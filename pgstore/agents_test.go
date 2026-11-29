package pgstore

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/learner"
)

func TestAgentsLearnAndRemember(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Role, Content string } `json:"messages"`
			Tools    []any                            `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.Tools) == 0 { // lesson or identity rewrite
			text := "Keep pacts while they pay."
			if strings.Contains(req.Messages[0].Content, "description of who you are") {
				text = "I am " + strings.Fields(req.Messages[0].Content)[2] + " and I hold grudges."
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
			return
		}
		call := map[string]any{"id": "c", "type": "function", "function": map[string]any{"name": "submit_decision",
			"arguments": `{"relations":[{"player":0,"hostility":0.7}]}`}}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"content": "", "tool_calls": []any{call}}}}})
	}))
	defer srv.Close()
	tr := learner.NewTrainer(nil, learner.Config{})
	r := arena.New(arena.Options{Reflect: true, Trainer: tr, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	cfg := arenaShortGame()
	for seed := int64(1); seed <= 2; seed++ {
		if _, _, err := s.Play(ctx, r, arena.AgentNames(), seed, cfg, 0, 4); err != nil {
			t.Fatal(err)
		}
	}
	var versions, withData int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*), count(data) FROM nets`).Scan(&versions, &withData); err != nil {
		t.Fatal(err)
	}
	if versions != 2 || withData != 1 {
		t.Fatalf("nets: %d versions, %d with weights; want 2 and 1 (only the latest)", versions, withData)
	}
	n, err := s.LatestNet(ctx)
	if err != nil || n == nil || n.Version != 2 || n.Games != 2 || !n.Compatible() {
		t.Fatalf("latest net: %+v %v", n, err)
	}
	mem, err := s.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := mem.Identity("agent-4"); got != "I am agent-4, and I hold grudges." {
		t.Fatalf("identity of agent-4: %q", got)
	}
}
