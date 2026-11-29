package pgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
	"tidebound/rl"
)

// Recorder streams one game into the database while it runs, so the UI can
// watch it live. Call Step after every engine step and Finish at the end.
// Writes are batched: at most one flush per FlushEvery of wall time.
type Recorder struct {
	S          *Store
	GameID     int64
	FlushEvery time.Duration

	g         *engine.Game
	every     float64
	nextFrame float64
	frames    []frameRow
	events    int // events already written
	msgs      int
	pactSig   map[int]string
	lastFlush time.Time
	agents    []*tracked
	turnIdx   int
	orders    int // order log entries already written
	chunk     int
}

// tracked is a diplomat seat whose decisions are streamed as they happen.
type tracked struct {
	a       *diplomat.Agent
	written int
}

// Track streams an agent's diplomacy turns (with token usage) into the
// turns table at each flush, so a live game shows them.
func (r *Recorder) Track(a *diplomat.Agent) { r.agents = append(r.agents, &tracked{a: a}) }

type frameRow struct {
	hour float64
	data []byte
}

// StartGame inserts the game and its seats and returns a recorder.
// jobID may be 0; frameEveryH <= 0 means 1.
func (s *Store) StartGame(ctx context.Context, g *engine.Game, seats []history.Seat, jobID int64, frameEveryH float64) (*Recorder, error) {
	if frameEveryH <= 0 {
		frameEveryH = 1
	}
	cfg, _ := json.Marshal(g.Cfg)
	mp, _ := json.Marshal(MapOf(g))
	var job any
	if jobID > 0 {
		job = jobID
	}
	r := &Recorder{S: s, g: g, every: frameEveryH, FlushEvery: 2 * time.Second, pactSig: map[int]string{},
		lastFlush: time.Now()}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `INSERT INTO games (job_id, seed, max_hours, config, map, frame_every_h)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, job, g.Seed, g.Cfg.MaxHours, cfg, mp, frameEveryH).Scan(&r.GameID); err != nil {
		return nil, err
	}
	rows := make([][]any, len(seats))
	for i, st := range seats {
		rows[i] = []any{r.GameID, st.Seat, st.Agent, st.Kind}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"seats"}, []string{"game_id", "seat", "agent", "kind"},
		pgx.CopyFromRows(rows)); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	g.RecordOrders = true // the order log replays the game exactly
	r.frame()
	r.nextFrame = g.T + frameEveryH
	return r, r.Flush(ctx)
}

func (r *Recorder) frame() {
	data, _ := json.Marshal(Compact(r.g.Observe(engine.None)))
	h := math.Round(r.g.T*100) / 100
	if n := len(r.frames); n > 0 && r.frames[n-1].hour == h {
		r.frames[n-1].data = data
		return
	}
	r.frames = append(r.frames, frameRow{h, data})
}

// Step records a frame when one is due and flushes when enough wall time
// has passed.
func (r *Recorder) Step(ctx context.Context) error {
	if r.g.T+1e-9 >= r.nextFrame {
		r.frame()
		r.nextFrame += r.every
	}
	if time.Since(r.lastFlush) >= r.FlushEvery {
		return r.Flush(ctx)
	}
	return nil
}

// Flush writes everything new since the last flush in one transaction.
func (r *Recorder) Flush(ctx context.Context) error {
	g := r.g
	tx, err := r.S.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if len(r.frames) > 0 {
		rows := make([][]any, len(r.frames))
		for i, f := range r.frames {
			rows[i] = []any{r.GameID, f.hour, string(f.data)}
		}
		// A frame hour can repeat only for the final frame; upsert those.
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE IF NOT EXISTS frames_in (game_id bigint, hour real, data json) ON COMMIT DELETE ROWS`); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"frames_in"}, []string{"game_id", "hour", "data"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO frames SELECT * FROM frames_in
			ON CONFLICT (game_id, hour) DO UPDATE SET data = EXCLUDED.data`); err != nil {
			return err
		}
	}
	if n := len(g.Events); n > r.events {
		var rows, br [][]any
		for i, e := range g.Events[r.events:] {
			data, _ := json.Marshal(e)
			t, _ := e["t"].(float64)
			typ, _ := e["type"].(string)
			rows = append(rows, []any{r.GameID, r.events + i, t, typ, data})
			if typ == "pact_broken" {
				br = append(br, []any{r.GameID, e["pact"], t, e["by"], e["against"]})
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"events"}, []string{"game_id", "seq", "t", "type", "data"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		if len(br) > 0 {
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{"breaches"}, []string{"game_id", "pact", "t", "by_seat", "against"}, pgx.CopyFromRows(br)); err != nil {
				return err
			}
		}
	}
	if n := len(g.Messages); n > r.msgs {
		var rows [][]any
		for _, m := range g.Messages[r.msgs:] {
			var pact any
			if m.Pact > 0 {
				pact = m.Pact
			}
			rows = append(rows, []any{r.GameID, m.ID, m.T, m.From, m.To, m.Kind, pact, m.Text})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, []string{"game_id", "id", "t", "sender", "recipient", "kind", "pact", "text"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
	}
	if n := len(g.OrderLog); n > r.orders {
		data, _ := json.Marshal(g.OrderLog[r.orders:])
		if _, err := tx.Exec(ctx, `INSERT INTO orders (game_id, chunk, t, data) VALUES ($1, $2, $3, $4)`,
			r.GameID, r.chunk, g.T, data); err != nil {
			return err
		}
	}
	var turns [][]any
	for _, tr := range r.agents {
		for _, t := range tr.a.Turns[tr.written:] {
			turns = append(turns, []any{r.GameID, r.turnIdx + len(turns), t.Seat, t.T, t.Brain, jsonOrNil(t.Prompt),
				t.Response, jsonOrNil(t.Decision), nilIfEmpty(t.Error), t.Fallback,
				t.PromptTokens, t.CompletionTokens, t.CachedTokens, t.Requests, t.LatencyMs})
		}
	}
	var groups [][]any
	for _, tr := range r.agents {
		src, ok := tr.a.Brain.(interface{ TakeGroups() []rl.Group })
		if !ok {
			continue
		}
		for _, gr := range src.TakeGroups() {
			cands, _ := json.Marshal(gr.Candidates)
			groups = append(groups, []any{r.GameID, gr.Seat, gr.T, gr.Agent, gr.Version, string(gr.Prompt),
				string(cands), gr.Chosen, gr.Mean, gr.Std})
		}
	}
	if len(groups) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"rl_groups"},
			[]string{"game_id", "seat", "t", "agent", "version", "prompt", "candidates", "chosen", "reward_mean", "reward_std"},
			pgx.CopyFromRows(groups)); err != nil {
			return err
		}
	}
	if len(turns) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"turns"},
			[]string{"game_id", "idx", "seat", "t", "brain", "prompt", "response", "decision", "error", "fallback",
				"prompt_tokens", "completion_tokens", "cached_tokens", "requests", "latency_ms"},
			pgx.CopyFromRows(turns)); err != nil {
			return err
		}
	}
	batch := &pgx.Batch{}
	for _, k := range g.Pacts {
		sig := fmt.Sprintf("%s|%v|%d|%d", k.Status, k.EndsAt, k.BrokenBy, k.Withdrawn)
		if r.pactSig[k.ID] == sig {
			continue
		}
		r.pactSig[k.ID] = sig
		batch.Queue(`INSERT INTO pacts (game_id, id, a, b, hours, proposed_at, started_at, ends_at, status, broken_by, withdrawn_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT (game_id, id) DO UPDATE SET started_at = EXCLUDED.started_at, ends_at = EXCLUDED.ends_at,
			status = EXCLUDED.status, broken_by = EXCLUDED.broken_by, withdrawn_by = EXCLUDED.withdrawn_by`,
			r.GameID, k.ID, k.A, k.B, k.Hours, k.ProposedAt, k.StartedAt, k.EndsAt, k.Status, k.BrokenBy, k.Withdrawn)
	}
	batch.Queue(`UPDATE games SET hour = $2 WHERE id = $1`, r.GameID, g.T)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	r.frames, r.events, r.msgs = r.frames[:0], len(g.Events), len(g.Messages)
	if n := len(g.OrderLog); n > r.orders {
		r.orders, r.chunk = n, r.chunk+1
	}
	r.turnIdx += len(turns)
	for _, tr := range r.agents {
		tr.written = len(tr.a.Turns)
	}
	r.lastFlush = time.Now()
	return nil
}

// Finish writes the final state, result, diplomacy turns and lessons.
func (r *Recorder) Finish(ctx context.Context, rec *history.Record) error {
	g := r.g
	r.frame()
	if err := r.Flush(ctx); err != nil {
		return err
	}
	res, _ := json.Marshal(g.Result)
	var winner any
	if g.Result.Winner >= 0 {
		winner = g.Result.Winner
	}
	tx, err := r.S.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	batch := &pgx.Batch{}
	for p := range g.Players {
		batch.Queue(`UPDATE seats SET ore = $3, ports = $4, alive = $5 WHERE game_id = $1 AND seat = $2`,
			r.GameID, p, g.Result.Ore[p], g.Result.Ports[p], g.Result.Alive[p])
	}
	if rec != nil {
		for a, txt := range rec.Reflections {
			batch.Queue(`INSERT INTO reflections (game_id, agent, text) VALUES ($1,$2,$3)
				ON CONFLICT (game_id, agent) DO UPDATE SET text = EXCLUDED.text`, r.GameID, a, txt)
		}
		for a, txt := range rec.Identities {
			batch.Queue(`INSERT INTO identities (game_id, agent, text) VALUES ($1,$2,$3)
				ON CONFLICT (game_id, agent) DO UPDATE SET text = EXCLUDED.text`, r.GameID, a, txt)
		}
	}
	batch.Queue(`UPDATE games SET status = 'done', finished_at = now(), hour = $2, winner = $3, reason = $4, result = $5
		WHERE id = $1`, r.GameID, g.T, winner, g.Result.Reason, res)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx) // diplomacy turns were streamed by Flush
}

// Fail marks the game failed.
func (r *Recorder) Fail(ctx context.Context, cause error) {
	_, _ = r.S.Pool.Exec(ctx, `UPDATE games SET status = 'failed', error = $2, finished_at = now() WHERE id = $1`,
		r.GameID, cause.Error())
}

func jsonOrNil(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
