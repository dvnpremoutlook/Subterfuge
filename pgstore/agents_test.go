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
		text := "Keep pacts while they pay."
		switch sys := req.Messages[0].Content; {
		case strings.Contains(sys, "description of who you are"):
			text = "I am " + strings.Fields(sys)[2] + " and I hold grudges."
		case strings.Contains(sys, "voice of decisions"):
			text = `{"messages":[{"to":-1,"text":"ahoy"}]}`
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
	}))
	defer srv.Close()
	tac := learner.NewTrainer(learner.TacticsSpec(), nil, learner.Config{})
	dip := learner.NewTrainer(diplomat.DiplomacySpec(), nil, learner.Config{})
	r := arena.New(arena.Options{Reflect: true, Tactics: tac, Diplomacy: dip, Voice: true, LLM: func(p string) *diplomat.LLM {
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
	for _, spec := range []learner.Spec{learner.TacticsSpec(), diplomat.DiplomacySpec()} {
		var versions, withData int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*), count(data) FROM nets WHERE model = $1`, spec.Model).Scan(&versions, &withData); err != nil {
			t.Fatal(err)
		}
		if versions != 2 || withData != 1 {
			t.Fatalf("%s: %d versions, %d with weights; want 2 and 1 (only the latest)", spec.Model, versions, withData)
		}
		n, err := s.LatestNet(ctx, spec.Model)
		if err != nil || n == nil || n.Version != 2 || n.Games != 2 || !n.Compatible(spec) {
			t.Fatalf("latest %s net: %+v %v", spec.Model, n, err)
		}
	}
	mem, err := s.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := mem.Identity("agent-4"); got != "I am agent-4, and I hold grudges." {
		t.Fatalf("identity of agent-4: %q", got)
	}
}
