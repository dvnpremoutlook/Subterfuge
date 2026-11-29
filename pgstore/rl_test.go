package pgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/rl"
)

func TestRLGroupsRecorded(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := n.Add(1)
		content := fmt.Sprintf(`{"stance":%q,"targets":[{"player":%d,"weight":3}]}`, []string{"aggressive", "economic", "defensive"}[k%3], k%4)
		if k%7 == 0 {
			content = "no json here"
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
			"usage": map[string]any{"prompt_tokens": 900, "completion_tokens": 40}})
	}))
	defer srv.Close()
	r := arena.New(arena.Options{RL: &rl.Config{Group: 3, Rollouts: 2}, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	cfg := arenaShortGame()
	g, _, err := s.Play(ctx, r, []string{"llm-strategist@v1", "dip-opportunist", "dip-loyal", "dip-paranoid"}, 4, cfg, 0, 4)
	if err != nil {
		t.Fatal(err)
	}
	var groups, bad, turns int
	s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE jsonb_array_length(candidates) <> 3 OR chosen < 0 OR agent <> 'llm-strategist@v1' OR version <> 'v1') FROM rl_groups`).Scan(&groups, &bad)
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM turns WHERE brain LIKE 'rl-%' AND error IS NULL`).Scan(&turns)
	if groups == 0 || bad != 0 || turns != groups {
		t.Fatalf("game ended at %.0f h: %d groups (%d malformed), %d RL turns", g.T, groups, bad, turns)
	}
	var invalid int
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM rl_groups, jsonb_array_elements(candidates) c WHERE c->>'error' IS NOT NULL AND (c->>'reward')::float = -0.1`).Scan(&invalid)
	if invalid == 0 {
		t.Fatal("invalid candidates were not stored with the penalty reward")
	}
}

// arenaShortGame ends games early so the test stays fast.
func arenaShortGame() *engine.Config {
	c := engine.DefaultConfig()
	c.MaxHours = 120
	return c
}
