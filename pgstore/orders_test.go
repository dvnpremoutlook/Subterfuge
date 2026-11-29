package pgstore

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"tidebound/arena"
	"tidebound/engine"
)

// TestOrderLogReplaysFromDB: the order log as stored (chunk by chunk, plus
// the game's seed, config and names) rebuilds the recorded game exactly.
func TestOrderLogReplaysFromDB(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	names := []string{"dip-strategist", "dip-opportunist", "dip-loyal", "greedy", "tuned"}
	g, _, err := s.Play(ctx, arena.New(arena.Options{}), names, 9, arenaShortGame(), 0, 4)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	var cfgRaw, mapRaw []byte
	var seed int64
	if err := s.Pool.QueryRow(ctx, `SELECT id, seed, config, map FROM games ORDER BY id DESC LIMIT 1`).Scan(&id, &seed, &cfgRaw, &mapRaw); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Pool.Query(ctx, `SELECT data FROM orders WHERE game_id = $1 ORDER BY chunk`, id)
	if err != nil {
		t.Fatal(err)
	}
	var log []engine.OrderRec
	chunks := 0
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var part []engine.OrderRec
		if err := json.Unmarshal(raw, &part); err != nil {
			t.Fatal(err)
		}
		log = append(log, part...)
		chunks++
	}
	if chunks < 1 || len(log) != len(g.OrderLog) {
		t.Fatalf("%d chunks, %d orders stored, %d recorded", chunks, len(log), len(g.OrderLog))
	}
	cfg := engine.DefaultConfig()
	if err := json.Unmarshal(cfgRaw, cfg); err != nil {
		t.Fatal(err)
	}
	var m MapInfo
	_ = json.Unmarshal(mapRaw, &m)
	r := engine.NewReplay(seed, cfg, m.Names, log)
	r.Run()
	if !reflect.DeepEqual(r.Result, g.Result) {
		t.Fatalf("replay result %+v, recorded %+v", r.Result, g.Result)
	}
}
