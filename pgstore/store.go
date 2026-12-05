// Package pgstore keeps games, replays, diplomacy, LLM transcripts, tuning
// archives and the job queue in Postgres. The simulation writes; the
// SvelteKit UI (ui/) reads, and only ever inserts or cancels jobs.
package pgstore

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tidebound/history"
	"tidebound/policy"
	"tidebound/rl"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DefaultURL is used when no -db flag or TIDE_DB is given.
const DefaultURL = "postgres://tide@127.0.0.1:5432/tidebound"

// Store is a connection pool plus helpers.
type Store struct{ Pool *pgxpool.Pool }

// Open connects and applies pending migrations.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect %s: %w", redact(url), err)
	}
	s := &Store{pool}
	if err := s.Migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func redact(url string) string {
	if i := strings.Index(url, "@"); i > 0 {
		if j := strings.Index(url, "://"); j > 0 && j < i {
			return url[:j+3] + "…" + url[i:]
		}
	}
	return url
}

// Close releases the pool.
func (s *Store) Close() { s.Pool.Close() }

// Migrate applies migrations/*.sql in name order, once each, under an
// advisory lock so concurrent workers do not race.
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(7461626)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(7461626)`)
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	names, _ := fs.Glob(migrations, "migrations/*.sql")
	sort.Strings(names)
	for _, n := range names {
		var done bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, n).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, _ := migrations.ReadFile(n)
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("%s: %w", n, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, n); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ------------------------------------------------------------------ archives

// SaveArchive creates or replaces a named tuning archive.
func (s *Store) SaveArchive(ctx context.Context, name string, a *policy.Archive) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO archives (name, evals, data) VALUES ($1, $2, $3)
		ON CONFLICT (name) DO UPDATE SET evals = EXCLUDED.evals, data = EXCLUDED.data, updated_at = now()`,
		name, a.Evals, data)
	return err
}

// LoadArchive reads a named archive.
func (s *Store) LoadArchive(ctx context.Context, name string) (*policy.Archive, error) {
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT data FROM archives WHERE name = $1`, name).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("no archive named %q", name)
	}
	if err != nil {
		return nil, err
	}
	var a policy.Archive
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	for _, e := range a.Elites {
		if e.Genome.HireWeights == nil {
			e.Genome.HireWeights = map[string]float64{}
		}
	}
	return &a, nil
}

// ------------------------------------------------------------------ reputations

// Memory is a snapshot of reputations and lessons, taken at the start of a
// game (agents judge each other by history up to that point).
type Memory struct {
	profiles   map[string]history.Profile
	lessons    map[string][]string
	identities map[string]string
}

// Identity implements diplomat.IdentitySource: the agent's latest self-description.
func (m *Memory) Identity(agent string) string { return m.identities[agent] }

// Profile implements diplomat.ProfileSource.
func (m *Memory) Profile(agent string) history.Profile {
	if p, ok := m.profiles[agent]; ok {
		return p
	}
	return history.Profile{Agent: agent, Reliability: 0.5, BetrayRate: 0.5}
}

// Lessons implements diplomat.ProfileSource.
func (m *Memory) Lessons(agent string, n int) []string {
	l := m.lessons[agent]
	if len(l) > n {
		l = l[:n]
	}
	return l
}

// Profiles reads the agent_profiles view.
func (s *Store) Profiles(ctx context.Context) (map[string]history.Profile, error) {
	rows, err := s.Pool.Query(ctx, `SELECT agent, games, wins, last_game, pacts_proposed, pacts_accepted,
		pacts_refused, pacts_kept, pacts_broken, pacts_withdrawn, times_betrayed, games_with_breach,
		mean_breach_h, messages_sent, reliability, betray_rate, win_rate FROM agent_profiles`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]history.Profile{}
	for rows.Next() {
		var p history.Profile
		var last int64
		if err := rows.Scan(&p.Agent, &p.Games, &p.Wins, &last, &p.Proposed, &p.Accepted, &p.Refused, &p.Kept,
			&p.Broken, &p.Withdrawn, &p.BetrayedBy, &p.BreakGames, &p.MeanBreachH, &p.Messages, &p.Reliability,
			&p.BetrayRate, &p.WinRate); err != nil {
			return nil, err
		}
		p.LastSeenGame = fmt.Sprint(last)
		out[p.Agent] = p
	}
	return out, rows.Err()
}

// Memory loads reputations and each agent's five latest lessons.
func (s *Store) Memory(ctx context.Context) (*Memory, error) {
	prof, err := s.Profiles(ctx)
	if err != nil {
		return nil, err
	}
	m := &Memory{profiles: prof, lessons: map[string][]string{}, identities: map[string]string{}}
	ids, err := s.Pool.Query(ctx, `SELECT DISTINCT ON (agent) agent, text FROM identities ORDER BY agent, game_id DESC`)
	if err != nil {
		return nil, err
	}
	for ids.Next() {
		var a, t string
		if err := ids.Scan(&a, &t); err != nil {
			ids.Close()
			return nil, err
		}
		m.identities[a] = t
	}
	ids.Close()
	if err := ids.Err(); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT agent, text FROM (
		SELECT r.agent, r.text, row_number() OVER (PARTITION BY r.agent ORDER BY r.game_id DESC) AS n
		FROM reflections r JOIN games g ON g.id = r.game_id WHERE g.status = 'done') x
		WHERE n <= 5 ORDER BY agent, n`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a, t string
		if err := rows.Scan(&a, &t); err != nil {
			return nil, err
		}
		m.lessons[a] = append(m.lessons[a], t)
	}
	return m, rows.Err()
}

// ------------------------------------------------------------------ jobs

// JobParams is jobs.params.
type JobParams struct {
	Seats       []string          `json:"seats"`
	Games       int               `json:"games"`
	Seed        int64             `json:"seed"`
	Set         map[string]string `json:"set,omitempty"`
	Archive     string            `json:"archive,omitempty"`
	FrameEveryH float64           `json:"frame_every_h,omitempty"`
	Variety     *float64          `json:"variety,omitempty"`
	Reflect     bool              `json:"reflect,omitempty"`
	// RL makes llm-* seats learners (see arena.Options.RL); RLVersion picks
	// which version learns; Lora says the model server has an adapter loaded.
	RL        *rl.Config `json:"rl,omitempty"`
	RLVersion string     `json:"rl_version,omitempty"`
	Lora      bool       `json:"lora,omitempty"`
	// Voice has an LLM write the agents' chat (the networks decide).
	Voice bool `json:"voice,omitempty"`
	// Train makes this a training job: Games fast self-play games, no LLM,
	// nothing recorded but the networks. Seats are ignored.
	Train *TrainParams `json:"train,omitempty"`
}

// TrainParams tune a training job (zero values take the defaults).
type TrainParams struct {
	Batch     int `json:"batch,omitempty"`      // games per update (32)
	EvalEvery int `json:"eval_every,omitempty"` // updates between evaluations (default: every 800 games)
	EvalGames int `json:"eval_games,omitempty"` // games per evaluation (24)
	// EvalEveryGames and LeagueEveryGames set checks and league snapshots in
	// training games, so runs with different batch sizes are measured on the
	// same schedule (defaults 800 and 320 games).
	EvalEveryGames   int     `json:"eval_every_games,omitempty"`
	LeagueEveryGames int     `json:"league_every_games,omitempty"`
	LeagueFixed      []int   `json:"league_fixed,omitempty"`       // versions kept in the league for good (opponent diversity)
	LeagueFixedShare float64 `json:"league_fixed_share,omitempty"` // share of league seats for them (0.5)
	// ScenarioShare of training games start from a replay-verified
	// mid-game position (an experiment's scenario pool, built from
	// ScenarioFrom's networks with ScenarioSources source games); 0 = none
	ScenarioShare   float64 `json:"scenario_share,omitempty"`
	ScenarioFrom    int     `json:"scenario_from,omitempty"`
	ScenarioSources int     `json:"scenario_sources,omitempty"`
	// PairedFixed (experiments): fixed lineups replace only recent
	// snapshots, drawn apart from the current/past draw
	PairedFixed bool `json:"paired_fixed,omitempty"`
}

// Job is a claimed job.
type Job struct {
	ID        int64
	Label     string
	Params    JobParams
	GamesDone int
}

// ClaimJob takes the oldest queued job, or returns nil when there is none.
func (s *Store) ClaimJob(ctx context.Context, worker string) (*Job, error) {
	var j Job
	var raw []byte
	err := s.Pool.QueryRow(ctx, `UPDATE jobs SET status = 'running', worker = $1, started_at = coalesce(started_at, now())
		WHERE id = (SELECT id FROM jobs WHERE status = 'queued' ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, label, params, games_done`, worker).Scan(&j.ID, &j.Label, &raw, &j.GamesDone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &j.Params); err != nil {
		s.FinishJob(ctx, j.ID, fmt.Errorf("bad params: %w", err))
		return nil, nil
	}
	return &j, nil
}

// AddJob queues a job (the UI does the same with SQL).
func (s *Store) AddJob(ctx context.Context, label string, p JobParams) (int64, error) {
	raw, _ := json.Marshal(p)
	var id int64
	err := s.Pool.QueryRow(ctx, `INSERT INTO jobs (label, params) VALUES ($1, $2) RETURNING id`, label, raw).Scan(&id)
	return id, err
}

// JobGameDone bumps a job's progress and reports whether it was cancelled.
func (s *Store) JobGameDone(ctx context.Context, id int64) (stop bool, err error) {
	var st string
	err = s.Pool.QueryRow(ctx, `UPDATE jobs SET games_done = games_done + 1 WHERE id = $1 RETURNING status`, id).Scan(&st)
	return st == "cancelled" || st == "paused", err
}

// JobStopped reports whether a job was cancelled or paused (its worker
// should stop it).
func (s *Store) JobStopped(ctx context.Context, id int64) bool {
	var st string
	_ = s.Pool.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1`, id).Scan(&st)
	return st == "cancelled" || st == "paused"
}

// JobStatus is a job's current status.
func (s *Store) JobStatus(ctx context.Context, id int64) string {
	var st string
	_ = s.Pool.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1`, id).Scan(&st)
	return st
}

// FinishJob marks a job done or failed. A cancelled job stays cancelled and
// a paused one stays paused (to be resumed later).
func (s *Store) FinishJob(ctx context.Context, id int64, jobErr error) error {
	st, msg := "done", ""
	if jobErr != nil {
		st, msg = "failed", jobErr.Error()
	}
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET status = CASE WHEN status IN ('cancelled', 'paused') THEN status ELSE $2 END,
		error = nullif($3, ''), finished_at = CASE WHEN status = 'paused' THEN NULL ELSE now() END WHERE id = $1`, id, st, msg)
	return err
}

// PauseJob pauses a queued or running job; its worker stops it after the
// game in progress. ResumeJob queues a paused job again.
func (s *Store) PauseJob(ctx context.Context, id int64) error {
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET status = 'paused' WHERE id = $1 AND status IN ('queued', 'running')`, id)
	return err
}

// ResumeJob queues a paused job again; it continues from its games done.
func (s *Store) ResumeJob(ctx context.Context, id int64) error {
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET status = 'queued', error = NULL WHERE id = $1 AND status = 'paused'`, id)
	return err
}

// ResetStale requeues jobs left running by a worker that died. Call it at
// worker start with that worker's name.
func (s *Store) ResetStale(ctx context.Context, worker string) error {
	if _, err := s.Pool.Exec(ctx, `UPDATE games SET status = 'failed', error = 'worker restarted', finished_at = now()
		WHERE status = 'running' AND job_id IN (SELECT id FROM jobs WHERE status = 'running' AND worker = $1)`, worker); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET status = 'queued' WHERE status = 'running' AND worker = $1`, worker)
	return err
}

// JobGamesDone is how many games a job has finished.
func (s *Store) JobGamesDone(ctx context.Context, id int64) int {
	var n int
	_ = s.Pool.QueryRow(ctx, `SELECT games_done FROM jobs WHERE id = $1`, id).Scan(&n)
	return n
}

// StartJob marks a job running on worker (for jobs a worker runs itself,
// such as an experiment's arms, instead of claiming them from the queue).
func (s *Store) StartJob(ctx context.Context, id int64, worker string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET status = 'running', worker = $2, started_at = now() WHERE id = $1`, id, worker)
	return err
}
