package pgstore

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"tidebound/learner"
)

// LatestNet loads the newest stored tactics network, or nil when there is none.
func (s *Store) LatestNet(ctx context.Context) (*learner.Net, error) {
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT data FROM nets WHERE data IS NOT NULL ORDER BY version DESC LIMIT 1`).Scan(&raw)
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
	return &n, nil
}

// SaveNet stores a training update: the metrics always, the weights as the
// new latest (older weights are dropped except every 25th version).
func (s *Store) SaveNet(ctx context.Context, n *learner.Net, gameID int64, m *learner.Metrics) error {
	data, _ := json.Marshal(n)
	met, _ := json.Marshal(m)
	var game any
	if gameID > 0 {
		game = gameID
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO nets (version, game_id, games, data, metrics) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (version) DO UPDATE SET game_id = EXCLUDED.game_id, games = EXCLUDED.games,
		data = EXCLUDED.data, metrics = EXCLUDED.metrics, created_at = now()`,
		n.Version, game, n.Games, data, met); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE nets SET data = NULL WHERE version < $1 AND version % 25 <> 0 AND data IS NOT NULL`,
		n.Version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
