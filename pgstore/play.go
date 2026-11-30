package pgstore

import (
	"context"

	"tidebound/arena"
	"tidebound/diplomat"
	"tidebound/engine"
	"tidebound/history"
)

// Play runs one game between the named seats, streaming it into the
// database. Agents read reputations as of the game's start.
func (s *Store) Play(ctx context.Context, r *arena.Roster, names []string, seed int64, cfg *engine.Config,
	jobID int64, frameEveryH float64) (*engine.Game, *history.Record, error) {
	mem, err := s.Memory(ctx)
	if err != nil {
		return nil, nil, err
	}
	rr := *r
	rr.Opt.Memory = mem
	g, seats, err := rr.Setup(names, seed, cfg)
	if err != nil {
		return nil, nil, err
	}
	rec, err := s.StartGame(ctx, g, arena.Seats(g), jobID, frameEveryH)
	if err != nil {
		return nil, nil, err
	}
	for _, b := range seats {
		if a, ok := b.(*diplomat.Agent); ok {
			rec.Track(a)
		}
	}
	for g.Result == nil {
		if err := ctx.Err(); err != nil {
			rec.Fail(context.Background(), err)
			return g, nil, err
		}
		g.Step()
		if err := rec.Step(ctx); err != nil {
			rec.Fail(context.Background(), err)
			return g, nil, err
		}
	}
	hr := rr.Record(g, seats)
	if err := rec.Finish(ctx, hr); err != nil {
		rec.Fail(context.Background(), err)
		return g, hr, err
	}
	for _, u := range rr.Learn(g, seats) {
		if err := s.SaveNet(ctx, u.Net, jobID, rec.GameID, &u.Metrics); err != nil {
			return g, hr, err
		}
	}
	return g, hr, nil
}
