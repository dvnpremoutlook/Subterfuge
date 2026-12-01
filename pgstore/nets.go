package pgstore

import (
	"fmt"
	"strconv"

	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"tidebound/arena"
	"tidebound/diplomat"

	"github.com/jackc/pgx/v5"

	"tidebound/learner"
)

// LatestNet loads a model's newest stored network, or nil when there is none.
func (s *Store) LatestNet(ctx context.Context, model string) (*learner.Net, error) {
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT data FROM nets WHERE model = $1 AND data IS NOT NULL
		ORDER BY version DESC LIMIT 1`, model).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var n learner.Net
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, err
	}
	n.Model = model
	return &n, nil
}

// NetAt is a model's latest stored weights at or before version (weights are
// kept for the latest version and every 250th), or nil if there are none.
func (s *Store) NetAt(ctx context.Context, model string, version int) (*learner.Net, error) {
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT data FROM nets WHERE model = $1 AND data IS NOT NULL AND version <= $2
		ORDER BY version DESC LIMIT 1`, model, version).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var n learner.Net
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, err
	}
	n.Model = model
	return &n, nil
}

// LatestVersion is a model's highest recorded version (0 if none), so a
// restarted model keeps numbering upward.
func (s *Store) LatestVersion(ctx context.Context, model string) (int, error) {
	var v int
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM nets WHERE model = $1`, model).Scan(&v)
	return v, err
}

// SaveNet stores a training update: the metrics always, the weights as the
// model's new latest (older weights are dropped except every 250th version).
// jobID and gameID say where it came from (0 = unknown).
func (s *Store) SaveNet(ctx context.Context, n *learner.Net, jobID, gameID int64, m *learner.Metrics) error {
	data, _ := json.Marshal(n)
	met, _ := json.Marshal(m)
	var game, job any
	if gameID > 0 {
		game = gameID
	}
	if jobID > 0 {
		job = jobID
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO nets (model, version, job_id, game_id, games, data, metrics) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (model, version) DO UPDATE SET job_id = EXCLUDED.job_id, game_id = EXCLUDED.game_id,
		games = EXCLUDED.games, data = EXCLUDED.data, metrics = EXCLUDED.metrics, created_at = now()`,
		n.Model, n.Version, job, game, n.Games, data, met); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE nets SET data = NULL WHERE model = $1 AND version < $2 AND version % 250 <> 0
		AND data IS NOT NULL AND NOT pinned`, n.Model, n.Version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveEval stores a training check.
func (s *Store) SaveEval(ctx context.Context, jobID int64, games int, data map[string]float64) error {
	var job any
	if jobID > 0 {
		job = jobID
	}
	raw, _ := json.Marshal(data)
	_, err := s.Pool.Exec(ctx, `INSERT INTO evals (job_id, games, data) VALUES ($1, $2, $3)`, job, games, raw)
	return err
}

// trainingLock is the advisory lock key held while a worker trains.
const trainingLock = 7140_2026

// TrainingLock takes the database-wide training lock on its own connection,
// so only one worker trains (and writes networks) at a time. ok is false if
// another worker holds it; release frees it.
func (s *Store) TrainingLock(ctx context.Context) (release func(), ok bool, err error) {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, trainingLock).Scan(&ok); err != nil || !ok {
		conn.Release()
		return nil, false, err
	}
	return func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, trainingLock)
		conn.Release()
	}, true, nil
}

// SaveBenchmark stores a benchmark between lineups a and b (jobID 0 = run by hand).
func (s *Store) SaveBenchmark(ctx context.Context, jobID int64, a, b string, games int, result any) error {
	var job any
	if jobID > 0 {
		job = jobID
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO benchmarks (job_id, a, b, games, data) VALUES ($1, $2, $3, $4, $5)`, job, a, b, games, raw)
	return err
}

// PinVersion pins every model's weights at version v (the nearest kept
// version at or before it, for each model), so they are never dropped.
// It returns the versions pinned, by model; models are matched by prefix
// (e.g. "tactics/" and "diplomacy/" for all agents).
func (s *Store) PinVersion(ctx context.Context, v int) (map[string]int, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE nets n SET pinned = true FROM (
			SELECT DISTINCT ON (model) model, version FROM nets
			WHERE data IS NOT NULL AND version <= $1 AND model LIKE '%/agent-%'
			ORDER BY model, version DESC) k
		WHERE n.model = k.model AND n.version = k.version RETURNING n.model, n.version`, v)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var m string
		var ver int
		if err := rows.Scan(&m, &ver); err != nil {
			return nil, err
		}
		out[m] = ver
	}
	return out, rows.Err()
}

// PinLatest pins every agent model's latest stored weights.
func (s *Store) PinLatest(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `UPDATE nets n SET pinned = true FROM (
			SELECT DISTINCT ON (model) model, version FROM nets
			WHERE data IS NOT NULL AND model LIKE '%/agent-%' ORDER BY model, version DESC) k
		WHERE n.model = k.model AND n.version = k.version`)
	return err
}

// JobStartVersion is the version a training job started from (0 = not set).
func (s *Store) JobStartVersion(ctx context.Context, id int64) int {
	var v *int
	_ = s.Pool.QueryRow(ctx, `SELECT start_version FROM jobs WHERE id = $1`, id).Scan(&v)
	if v == nil {
		return 0
	}
	return *v
}

// SetJobStartVersion records the version a training job started from.
func (s *Store) SetJobStartVersion(ctx context.Context, id int64, v int) error {
	_, err := s.Pool.Exec(ctx, `UPDATE jobs SET start_version = $2 WHERE id = $1 AND start_version IS NULL`, id, v)
	return err
}

// AnalysisExport writes, as one gzipped JSON document, what analysing
// training needs and nothing else (no weights, games or frames): every job,
// every training check and benchmark, and each agent model's metrics at
// every 25th version, each run's first and last versions and every pinned
// version. It is usually a few MB. (Row aliases must not match a column
// name: json_agg(b) over a table with a column b aggregates the column.)
func (s *Store) AnalysisExport(ctx context.Context, w io.Writer) error {
	var doc []byte
	err := s.Pool.QueryRow(ctx, `SELECT json_build_object(
		'exported_at', now(),
		'jobs', (SELECT coalesce(json_agg(row_j ORDER BY row_j.id), '[]') FROM (SELECT id, created_at, status, label, params, worker,
			started_at, finished_at, games_done, error, start_version FROM jobs) row_j),
		'evals', (SELECT coalesce(json_agg(row_e ORDER BY row_e.id), '[]') FROM (SELECT id, job_id, games, created_at, data FROM evals) row_e),
		'benchmarks', (SELECT coalesce(json_agg(row_b ORDER BY row_b.id), '[]') FROM (SELECT id, job_id, created_at, a, b, games, data FROM benchmarks) row_b),
		'nets', (SELECT coalesce(json_agg(row_n ORDER BY row_n.model, row_n.version), '[]') FROM (
			SELECT model, version, job_id, games, created_at, pinned, metrics FROM (
				SELECT *, row_number() OVER (PARTITION BY model, job_id ORDER BY version) AS i,
					row_number() OVER (PARTITION BY model, job_id ORDER BY version DESC) AS j
				FROM nets WHERE model LIKE '%/agent-%') x
			WHERE version % 25 = 0 OR pinned OR i = 1 OR j = 1) row_n)
	)`).Scan(&doc)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(w)
	if _, err := zw.Write(doc); err != nil {
		return err
	}
	return zw.Close()
}

// LoadLineup loads every agent's networks: "latest", "fresh", or as they
// were at a version (the nearest kept weights at or before it).
func (s *Store) LoadLineup(ctx context.Context, which string) (arena.Lineup, string, error) {
	if which == "fresh" {
		return arena.FreshLineup(), "untrained", nil
	}
	v := 0
	if which != "latest" {
		n, err := strconv.Atoi(which)
		if err != nil || n <= 0 {
			return arena.Lineup{}, "", fmt.Errorf("%q: want latest, fresh or a version", which)
		}
		v = n
	}
	tac, dip := map[string]*learner.Net{}, map[string]*learner.Net{}
	got := 0
	for _, a := range arena.AgentNames() {
		for i, spec := range []learner.Spec{learner.TacticsSpec().ForAgent(a), diplomat.DiplomacySpec().ForAgent(a)} {
			var n *learner.Net
			var err error
			if v == 0 {
				n, err = s.LatestNet(ctx, spec.Model)
			} else {
				n, err = s.NetAt(ctx, spec.Model, v)
			}
			if err != nil {
				return arena.Lineup{}, "", err
			}
			if n == nil {
				return arena.Lineup{}, "", fmt.Errorf("%s: no weights at or before %s", spec.Model, which)
			}
			if a == "agent-1" && i == 0 {
				got = n.Version
			}
			if up, ok := spec.Upgrade(n, 1); ok {
				n = up
			}
			if err := n.Validate(spec); err != nil {
				return arena.Lineup{}, "", err
			}
			if i == 0 {
				tac[a] = n
			} else {
				dip[a] = n
			}
		}
	}
	return arena.LineupOf(tac, dip), fmt.Sprintf("v%d", got), nil
}
