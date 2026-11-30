package pgstore

import (
	"context"
	"encoding/json"
	"errors"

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
		AND data IS NOT NULL`, n.Model, n.Version); err != nil {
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
