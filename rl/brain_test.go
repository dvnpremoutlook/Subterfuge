package rl_test

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/rl"
)

// fakeModel answers sampling requests with varied decisions: different
// stances and targets, sometimes a betrayal, sometimes unusable text.
func fakeModel(t *testing.T) *httptest.Server {
	var mu sync.Mutex
	rng := rand.New(rand.NewSource(1))
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "do not call tools") && strings.Contains(string(body), `"tools":`) {
			t.Errorf("sampling request must not offer tools")
		}
		mu.Lock()
		k := rng.Intn(10)
		target := rng.Intn(8)
		mu.Unlock()
		stances := []string{"aggressive", "economic", "defensive", "balanced"}
		content := fmt.Sprintf(`{"stance":%q,"targets":[{"player":%d,"weight":%d}],"messages":[{"to":-1,"text":"move %d"}]}`,
			stances[k%4], target, 1+k%3, k)
		if k == 9 {
			content = "I refuse to answer in JSON."
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": content, "reasoning_content": "thinking"}}},
			"usage":   map[string]any{"prompt_tokens": 1000, "completion_tokens": 50}})
	}))
}

func TestRLGroups(t *testing.T) {
	srv := fakeModel(t)
	defer srv.Close()
	r := arena.New(arena.Options{RL: &rl.Config{Group: 4, Rollouts: 2}, LLM: func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		l.URL, l.Timeout = srv.URL+"/v1", 5*time.Second
		return l
	}})
	names := []string{"llm-strategist@v1", "dip-opportunist", "dip-loyal", "llm-paranoid@base"}
	g, seats, err := r.Setup(names, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	learner := seats[0].(*diplomat.Agent)
	b, ok := learner.Brain.(*rl.Brain)
	if !ok {
		t.Fatalf("seat 0 is not a learner: %T", learner.Brain)
	}
	if _, ok := seats[3].(*diplomat.Agent).Brain.(*rl.Brain); ok {
		t.Fatal("@base seats must not learn")
	}
	start := time.Now()
	for g.Result == nil && g.T < 60 {
		g.Step()
	}
	groups := b.TakeGroups()
	if len(groups) < 5 {
		t.Fatalf("only %d groups in 60 game-hours", len(groups))
	}
	spread, invalid := 0, 0
	for _, gr := range groups {
		if len(gr.Candidates) != 4 || gr.Agent != "llm-strategist@v1" || gr.Version != "v1" || len(gr.Prompt) == 0 {
			t.Fatalf("bad group %+v", gr)
		}
		for i, c := range gr.Candidates {
			if c.Decision == nil {
				invalid++
				if c.Reward != rl.InvalidReward || i == gr.Chosen {
					t.Fatalf("invalid candidate scored %v / chosen", c.Reward)
				}
				continue
			}
			if c.Reward < 0 || c.Reward > 1 || len(c.Rewards) != 2 {
				t.Fatalf("reward %v rewards %v", c.Reward, c.Rewards)
			}
			if c.Reward > gr.Candidates[gr.Chosen].Reward {
				t.Fatal("chosen candidate is not the best")
			}
		}
		if gr.Std > 0 {
			spread++
		}
	}
	if spread == 0 || invalid == 0 {
		t.Fatalf("groups with reward spread %d, invalid candidates %d", spread, invalid)
	}
	if b.TakeGroups() != nil {
		t.Fatal("TakeGroups should drain")
	}
	t.Logf("%d groups in %.1fs, %d with reward spread", len(groups), time.Since(start).Seconds(), spread)
}
