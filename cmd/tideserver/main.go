// Command tideserver serves the browser UI: play live against bots, or watch
// replays of bot games.
//
//	go run ./cmd/tideserver -addr :8080
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"tidebound/arena"
	"tidebound/bots"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/policy"
	"tidebound/spec"
	"tidebound/web"
)

var roster = arena.New(arena.Options{})

// human is the browser player's seat: it never acts on its own and answers
// hire offers through orders.
type human struct{ bots.Base }

func (*human) Act(*engine.Observation, *engine.Orders) {}
func (*human) DeferHire() bool                         { return true }
func (*human) FirstCheckin() float64                   { return math.Inf(1) }

type session struct {
	mu     sync.Mutex
	g      *engine.Game
	human  int // engine.None when spectating
	paused bool
	speed  float64 // game hours per real second
	acc    float64
}

func (s *session) loop() {
	const frame = 50 * time.Millisecond
	t := time.NewTicker(frame)
	for range t.C {
		s.mu.Lock()
		if s.g != nil && !s.paused && s.g.Result == nil {
			s.acc += s.speed * frame.Seconds()
			for s.acc >= s.g.Cfg.TickH && s.g.Result == nil {
				s.acc -= s.g.Cfg.TickH
				s.g.Step()
			}
		}
		s.mu.Unlock()
	}
}

type newReq struct {
	Bots  []string `json:"bots"`
	Seed  *int64   `json:"seed"`
	Human bool     `json:"human"`
	Speed float64  `json:"speed"`
	Name  string   `json:"name"`
}

func (s *session) newGame(r newReq) error {
	seed := time.Now().UnixNano() % 1_000_000
	if r.Seed != nil {
		seed = *r.Seed
	}
	var seats []engine.Bot
	var names []string
	h := engine.None
	if r.Human {
		h = 0
		seats = append(seats, &human{})
		name := r.Name
		if name == "" {
			name = "You"
		}
		names = append(names, name)
	}
	for _, b := range r.Bots {
		bot, err := roster.Bot(b)
		if err != nil {
			return err
		}
		seats = append(seats, bot)
		names = append(names, b)
	}
	if len(seats) < 2 || len(seats) > 10 {
		return errf("need 2-10 players")
	}
	s.g = engine.New(seats, seed, nil, seatNames(names))
	s.human, s.paused, s.acc = h, false, 0
	s.speed = r.Speed
	if s.speed <= 0 {
		s.speed = 1
	}
	return nil
}

// seatNames numbers repeated names: greedy, greedy -> greedy 1, greedy 2.
func seatNames(names []string) []string {
	count, seen := map[string]int{}, map[string]int{}
	for _, n := range names {
		count[n]++
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = n
		if count[n] > 1 {
			seen[n]++
			out[i] = fmt.Sprintf("%s %d", n, seen[n])
		}
	}
	return out
}

func errf(f string, a ...any) error { return fmt.Errorf(f, a...) }

// publicEvent reports whether the human may see an event.
func publicEvent(e engine.Event, me int) bool {
	if me == engine.None {
		return true
	}
	switch e["type"] {
	case "eliminated", "game_over", "capture", "back", "build_rig", "rig_lost":
		return true
	case "message":
		if e["to"] == engine.None {
			return true
		}
	}
	for _, k := range []string{"player", "from", "to", "attacker", "defender", "a", "b", "by", "against"} {
		if v, ok := e[k].(int); ok && v == me {
			return true
		}
	}
	return false
}

type stateResp struct {
	Obs    *engine.Observation `json:"obs"`
	Events []engine.Event      `json:"events"`
	Next   int                 `json:"next"`
	Paused bool                `json:"paused"`
	Speed  float64             `json:"speed"`
	Human  int                 `json:"human"`
	Seed   int64               `json:"seed"`
}

func (s *session) state(since int) *stateResp {
	if s.g == nil {
		return nil
	}
	r := &stateResp{Obs: s.g.Observe(s.human), Paused: s.paused, Speed: s.speed, Human: s.human,
		Seed: s.g.Seed, Next: len(s.g.Events), Events: []engine.Event{}}
	if since < 0 || since > len(s.g.Events) {
		since = 0
	}
	for _, e := range s.g.Events[since:] {
		if publicEvent(e, s.human) {
			r.Events = append(r.Events, e)
		}
	}
	return r
}

type orderReq struct {
	Type   string  `json:"type"`
	Src    int     `json:"src"`
	Target int     `json:"target"`
	Crew   int     `json:"crew"`
	Specs  []int   `json:"specs"`
	Gift   bool    `json:"gift"`
	Ship   int     `json:"ship"`
	Order  int     `json:"order"`
	On     bool    `json:"on"`
	Kind   string  `json:"kind"`
	Text   string  `json:"text"`
	Hours  float64 `json:"hours"`
	Pact   int     `json:"pact"`
}

func (s *session) order(o orderReq) bool {
	if s.g == nil || s.human == engine.None || s.g.Result != nil {
		return false
	}
	ord := s.g.OrdersFor(s.human)
	switch o.Type {
	case "launch":
		return ord.Launch(o.Src, o.Target, o.Crew, o.Specs, o.Gift) != 0
	case "intercept":
		return ord.Intercept(o.Src, o.Ship, o.Crew, o.Specs) != 0
	case "cancel":
		return ord.Cancel(o.Order)
	case "rig":
		return ord.BuildRig(o.Target)
	case "shield":
		return ord.Shield(o.Target, o.On)
	case "back":
		return ord.Back(o.Target)
	case "hire":
		return ord.Hire(o.Kind)
	case "say":
		return ord.Say(o.Target, o.Text) != 0
	case "propose":
		return ord.Propose(o.Target, o.Hours, o.Text) != 0
	case "accept":
		return ord.Accept(o.Pact, o.Text)
	case "reject":
		return ord.Reject(o.Pact, o.Text)
	case "withdraw":
		return ord.Withdraw(o.Pact, o.Text)
	}
	return false
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	archPath := flag.String("archive", "", "tuned policy archive (tidetune output)")
	histDir := flag.String("history", "", "history directory, for agents' reputations and lessons")
	llmURL := flag.String("llm-url", "", "OpenAI-compatible base URL for llm-* seats")
	llmModel := flag.String("llm-model", "", "model for llm-* seats")
	flag.Parse()
	opt := arena.Options{}
	if *archPath != "" {
		a, err := policy.Load(*archPath)
		if err != nil {
			log.Fatal(err)
		}
		opt.Archive = a
	}
	if *histDir != "" {
		st, err := history.Open(*histDir)
		if err != nil {
			log.Fatal(err)
		}
		opt.Store = st
	}
	opt.LLM = func(p string) *diplomat.LLM {
		l := diplomat.NewLLM(p)
		if *llmURL != "" {
			l.URL = *llmURL
		}
		if *llmModel != "" {
			l.Model = *llmModel
		}
		return l
	}
	roster = arena.New(opt)

	s := &session{}
	_ = s.newGame(newReq{Bots: []string{"greedy", "greedy-aggro", "greedy-miner", "greedy", "random"}, Human: true, Speed: 1})
	s.paused = true
	go s.loop()

	mux := http.NewServeMux()
	static, _ := fs.Sub(web.Static, "static")
	mux.Handle("/", http.FileServer(http.FS(static)))

	mux.HandleFunc("/api/meta", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"specialists": spec.Specialists(), "bots": roster.Names()})
	})
	mux.HandleFunc("/api/rules", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(spec.RulesMarkdown()))
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		s.mu.Lock()
		st := s.state(since)
		s.mu.Unlock()
		writeJSON(w, st)
	})
	mux.HandleFunc("POST /api/new", func(w http.ResponseWriter, r *http.Request) {
		var req newReq
		if err := readJSON(r, &req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		s.mu.Lock()
		err := s.newGame(req)
		s.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/order", func(w http.ResponseWriter, r *http.Request) {
		var req orderReq
		if err := readJSON(r, &req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		s.mu.Lock()
		ok := s.order(req)
		s.mu.Unlock()
		writeJSON(w, map[string]bool{"ok": ok})
	})
	mux.HandleFunc("POST /api/control", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Paused *bool    `json:"paused"`
			Speed  *float64 `json:"speed"`
			Step   float64  `json:"step"` // advance this many hours now
		}
		if err := readJSON(r, &req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		s.mu.Lock()
		if req.Paused != nil {
			s.paused = *req.Paused
		}
		if req.Speed != nil && *req.Speed > 0 {
			s.speed = math.Min(*req.Speed, 200)
		}
		if s.g != nil {
			end := s.g.T + math.Min(req.Step, 48)
			for s.g.Result == nil && s.g.T+1e-9 < end {
				s.g.Step()
			}
		}
		s.mu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/replay", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		seed, err := strconv.ParseInt(q.Get("seed"), 10, 64)
		if err != nil {
			seed = rand.Int63n(1_000_000)
		}
		names := strings.Split(q.Get("bots"), ",")
		if q.Get("bots") == "" {
			names = []string{"greedy", "greedy", "greedy-aggro", "greedy-miner", "random", "passive"}
		}
		var seats []engine.Bot
		for _, n := range names {
			b, err := roster.Bot(n)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			seats = append(seats, b)
		}
		g := engine.New(seats, seed, nil, seatNames(names))
		g.SnapshotEveryH = 1
		g.Run()
		writeJSON(w, map[string]any{"meta": map[string]any{"seed": seed, "bots": names},
			"snapshots": g.Snapshots, "events": g.Events, "result": g.Result})
	})

	log.Printf("Tidebound UI on http://%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
