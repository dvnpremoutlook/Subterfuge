// Command tidegym exposes the policy's attack choice as a reinforcement
// learning environment over JSON lines on stdin/stdout (see python/).
//
// Each step the learner sees up to max_targets candidate attacks proposed by
// the tuned policy, plus a final "launch nothing" candidate, as feature
// vectors (policy.FeatureNames), and answers with an index. Defence and rig
// building stay heuristic. The reward is 0 until the game ends, then
// policy.Score: 1 for a win, else up to 0.5 for ore and survival.
//
//	-> {"cmd":"reset","seed":1,"seats":["greedy","greedy-aggro","dip-opportunist"],"learner_seat":-1}
//	<- {"cands":[[...13 floats...],...],"t":0,"done":false,"reward":0,"seat":2}
//	-> {"cmd":"step","action":0}
//	<- ... {"done":true,"reward":1,"winner":2}
//	-> {"cmd":"info"}   (feature names)    -> {"cmd":"close"}
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"

	"tidebound/arena"
	"tidebound/engine"
	"tidebound/policy"
)

type request struct {
	Cmd         string   `json:"cmd"`
	Seed        int64    `json:"seed"`
	Seats       []string `json:"seats"`
	LearnerSeat *int     `json:"learner_seat"`
	Action      int      `json:"action"`
}

type reply struct {
	Cands    [][]float64 `json:"cands,omitempty"`
	T        float64     `json:"t"`
	Done     bool        `json:"done"`
	Reward   float64     `json:"reward"`
	Seat     int         `json:"seat"`
	Winner   *int        `json:"winner,omitempty"`
	Features []string    `json:"features,omitempty"`
	Error    string      `json:"error,omitempty"`
}

type episode struct {
	out  chan reply
	act  chan int
	quit chan struct{}
}

func main() {
	archPath := flag.String("archive", "", "archive whose best genome the learner plays (default genome otherwise)")
	flag.Parse()
	var arch *policy.Archive
	if *archPath != "" {
		a, err := policy.Load(*archPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		arch = a
	}
	genome := policy.DefaultGenome()
	if arch != nil && arch.Best() != nil {
		genome = arch.Best().Genome.Clone()
	}
	roster := arena.New(arena.Options{Archive: arch})

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<24)
	enc := json.NewEncoder(os.Stdout)
	var ep *episode
	stop := func() {
		if ep != nil {
			close(ep.quit)
			ep = nil
		}
	}
	for in.Scan() {
		var req request
		if err := json.Unmarshal(in.Bytes(), &req); err != nil {
			enc.Encode(reply{Error: err.Error()})
			continue
		}
		switch req.Cmd {
		case "info":
			enc.Encode(reply{Features: policy.FeatureNames})
		case "close":
			stop()
			return
		case "reset":
			stop()
			r, e := start(req, roster, genome)
			ep = e
			enc.Encode(r)
		case "step":
			if ep == nil {
				enc.Encode(reply{Error: "no episode; send reset"})
				continue
			}
			ep.act <- req.Action
			r := <-ep.out
			if r.Done {
				ep = nil
			}
			enc.Encode(r)
		default:
			enc.Encode(reply{Error: "unknown cmd " + req.Cmd})
		}
	}
	stop()
}

func start(req request, roster *arena.Roster, genome policy.Genome) (reply, *episode) {
	seats := req.Seats
	if len(seats) == 0 {
		seats = []string{"greedy", "greedy-aggro", "greedy-miner", "greedy", "random"}
	}
	n := len(seats) + 1
	seat := rand.New(rand.NewSource(req.Seed)).Intn(n)
	if req.LearnerSeat != nil && *req.LearnerSeat >= 0 && *req.LearnerSeat < n {
		seat = *req.LearnerSeat
	}
	ep := &episode{out: make(chan reply), act: make(chan int), quit: make(chan struct{})}
	learner := policy.New(genome.Clone())
	learner.Chooser = func(obs *engine.Observation, cands []policy.Candidate) int {
		r := reply{T: obs.T, Seat: seat}
		for _, c := range cands {
			r.Cands = append(r.Cands, c.Features)
		}
		select {
		case ep.out <- r:
		case <-ep.quit:
			return len(cands) - 1
		}
		select {
		case a := <-ep.act:
			return a
		case <-ep.quit:
			return len(cands) - 1
		}
	}
	var bots []engine.Bot
	names := make([]string, 0, n)
	for i, k := 0, 0; i < n; i++ {
		if i == seat {
			bots = append(bots, learner)
			names = append(names, "learner")
			continue
		}
		b, err := roster.Bot(seats[k])
		if err != nil {
			return reply{Error: err.Error(), Done: true}, nil
		}
		bots = append(bots, b)
		names = append(names, seats[k])
		k++
	}
	go func() {
		g := engine.New(bots, req.Seed, nil, names)
		res := g.Run()
		w := res.Winner
		select {
		case ep.out <- reply{T: g.T, Done: true, Seat: seat, Winner: &w, Reward: policy.Score(res, seat, g.Cfg.VictoryOre)}:
		case <-ep.quit:
		}
	}()
	return <-ep.out, ep
}
