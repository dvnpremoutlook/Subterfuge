// Command tidehist reads a history directory written by tidesim -history.
//
//	go run ./cmd/tidehist -history hist profiles          reputation table
//	go run ./cmd/tidehist -history hist lessons llm-strategist
//	go run ./cmd/tidehist -history hist export-sft -out sft.jsonl [-keep win|top2|all] [-agent llm-strategist]
//
// export-sft writes chat-format JSONL ({"messages":[system,user,assistant]})
// from LLM diplomacy turns, the assistant reply being the decision JSON. Keep
// only turns from games the seat won (-keep win, default) to build a
// rejection-sampling fine-tuning set for a LoRA adapter.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"tidebound/history"
)

func main() {
	dir := flag.String("history", "hist", "history directory")
	out := flag.String("out", "sft.jsonl", "export-sft output")
	keep := flag.String("keep", "win", "export-sft: turns from seats that won (win), finished top-2 by ore (top2), or all")
	agent := flag.String("agent", "", "export-sft: only this agent (default every llm-* agent)")
	flag.Parse()
	st, err := history.Open(*dir)
	if err != nil {
		fail("%v", err)
	}
	switch flag.Arg(0) {
	case "", "profiles":
		profiles(st)
	case "lessons":
		for _, l := range st.Lessons(flag.Arg(1), 20) {
			fmt.Println("-", l)
		}
	case "export-sft":
		n, err := exportSFT(st, *out, *keep, *agent)
		if err != nil {
			fail("%v", err)
		}
		fmt.Printf("wrote %d examples to %s\n", n, *out)
	default:
		fail("unknown command %q (profiles, lessons, export-sft)", flag.Arg(0))
	}
}

func profiles(st *history.Store) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "agent\tgames\twin%\tpacts kept\tbroken\tbetrayed\tbetray rate\tbreak at h\tmsgs/game\t")
	for _, p := range st.AllProfiles() {
		mpg := 0.0
		if p.Games > 0 {
			mpg = float64(p.Messages) / float64(p.Games)
		}
		fmt.Fprintf(w, "%s\t%d\t%.1f\t%d\t%d\t%d\t%.2f\t%.0f\t%.1f\t\n", p.Agent, p.Games, 100*p.WinRate,
			p.Kept, p.Broken, p.BetrayedBy, p.BetrayRate, p.MeanBreachH, mpg)
	}
	w.Flush()
	fmt.Printf("%d games\n", len(st.Records()))
}

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func exportSFT(st *history.Store, path, keep, agent string) (int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	n := 0
	for _, r := range st.Records() {
		if r.Result == nil {
			continue
		}
		rank := make([]int, len(r.Result.Ore))
		for i := range rank {
			rank[i] = i
		}
		sort.SliceStable(rank, func(i, j int) bool { return r.Result.Ore[rank[i]] > r.Result.Ore[rank[j]] })
		good := func(seat int) bool {
			switch keep {
			case "all":
				return true
			case "top2":
				return seat == r.Result.Winner || (len(rank) > 1 && (rank[0] == seat || rank[1] == seat))
			}
			return seat == r.Result.Winner
		}
		for _, t := range r.Turns {
			a := r.Agent(t.Seat)
			if t.Error != "" || t.Fallback || len(t.Prompt) == 0 || len(t.Decision) == 0 || !good(t.Seat) {
				continue
			}
			if agent != "" && a != agent || agent == "" && !strings.HasPrefix(a, "llm-") {
				continue
			}
			var msgs []chatMsg
			if json.Unmarshal(t.Prompt, &msgs) != nil || len(msgs) < 2 {
				continue
			}
			ex := map[string]any{"messages": []chatMsg{msgs[0], msgs[1], {Role: "assistant", Content: string(t.Decision)}},
				"meta": map[string]any{"game": r.ID, "agent": a, "seat": t.Seat, "hour": t.T, "won": t.Seat == r.Result.Winner}}
			if err := enc.Encode(ex); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "tidehist: "+f+"\n", a...)
	os.Exit(2)
}
