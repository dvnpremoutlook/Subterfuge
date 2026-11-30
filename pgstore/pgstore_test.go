package pgstore

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"tidebound/arena"
	"tidebound/history"
	"tidebound/policy"
)

// testDB creates a throwaway database on the server named by TIDE_TEST_DB
// (a URL whose database is used only to connect) and drops it afterwards.
func testDB(t *testing.T) *Store {
	url := os.Getenv("TIDE_TEST_DB")
	if url == "" {
		t.Skip("set TIDE_TEST_DB=postgres://user@host:port/postgres to run Postgres tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("tidebound_test_%d", rand.Int63())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	i := strings.LastIndex(url, "/")
	s, err := Open(ctx, url[:i+1]+name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.Close()
		admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})
	return s
}

func TestRecordAndProfiles(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	r := arena.New(arena.Options{})
	names := []string{"dip-strategist", "dip-opportunist", "dip-loyal", "dip-paranoid", "greedy", "greedy-aggro"}
	var recs []*history.Record
	for seed := int64(1); seed <= 8; seed++ {
		g, rec, err := s.Play(ctx, r, names, seed, nil, 0, 4)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rec)
		var id int64
		var nEv, nFr, nMsg int
		var last float64
		s.Pool.QueryRow(ctx, `SELECT max(id) FROM games`).Scan(&id)
		s.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE game_id=$1`, id).Scan(&nEv)
		s.Pool.QueryRow(ctx, `SELECT count(*), max(hour) FROM frames WHERE game_id=$1`, id).Scan(&nFr, &last)
		s.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE game_id=$1`, id).Scan(&nMsg)
		if nEv != len(g.Events) || nMsg != len(g.Messages) {
			t.Fatalf("game %d: %d/%d events, %d/%d messages", id, nEv, len(g.Events), nMsg, len(g.Messages))
		}
		if want := int(g.T/4) + 1; nFr < want || float32(last) != float32(roundH(g.T)) {
			t.Fatalf("game %d: %d frames (want >= %d), last %.2f vs %.2f", id, nFr, want, last, g.T)
		}
	}
	want := history.Profiles(recs)
	got, err := s.Profiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for a, w := range want {
		gp := got[a]
		gp.LastSeenGame, w.LastSeenGame = "", ""
		if !reflect.DeepEqual(gp, *w) {
			t.Errorf("profile %s\n sql %+v\n go  %+v", a, gp, *w)
		}
	}
	mem, err := s.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l := mem.Lessons("dip-opportunist", 5); len(l) != 5 {
		t.Fatalf("lessons %v", l)
	}
	var turns, recTurns int
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM turns`).Scan(&turns)
	for _, r := range recs {
		recTurns += len(r.Turns)
	}
	if turns == 0 || turns != recTurns {
		t.Fatalf("%d diplomacy turns stored, %d played", turns, recTurns)
	}
}

func roundH(h float64) float64 { return float64(int(h*100+0.5)) / 100 }

func TestJobsAndArchives(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	id, err := s.AddJob(ctx, "x", JobParams{Seats: []string{"greedy", "random"}, Games: 3})
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.ClaimJob(ctx, "w1")
	if err != nil || j == nil || j.ID != id || j.Params.Games != 3 {
		t.Fatalf("claim %+v %v", j, err)
	}
	if j2, _ := s.ClaimJob(ctx, "w2"); j2 != nil {
		t.Fatal("job claimed twice")
	}
	if c, _ := s.JobGameDone(ctx, id); c {
		t.Fatal("not cancelled yet")
	}
	s.Pool.Exec(ctx, `UPDATE jobs SET status='cancelled' WHERE id=$1`, id)
	if !s.JobStopped(ctx, id) {
		t.Fatal("cancel not seen")
	}
	s.FinishJob(ctx, id, nil)
	var st string
	var done int
	s.Pool.QueryRow(ctx, `SELECT status, games_done FROM jobs WHERE id=$1`, id).Scan(&st, &done)
	if st != "cancelled" || done != 1 {
		t.Fatalf("status %s done %d", st, done)
	}
	// stale running jobs of a restarted worker go back to the queue
	id2, _ := s.AddJob(ctx, "y", JobParams{Seats: []string{"greedy", "random"}, Games: 1})
	s.ClaimJob(ctx, "w9")
	if err := s.ResetStale(ctx, "w9"); err != nil {
		t.Fatal(err)
	}
	if j, _ := s.ClaimJob(ctx, "w9"); j == nil || j.ID != id2 {
		t.Fatal("stale job not requeued")
	}

	a := &policy.Archive{Evals: 7}
	a.Offer(&policy.Elite{Cell: [2]int{1, 2}, Fitness: 0.4, Games: 9, Genome: policy.DefaultGenome()})
	if err := s.SaveArchive(ctx, "main", a); err != nil {
		t.Fatal(err)
	}
	a.Evals = 8
	if err := s.SaveArchive(ctx, "main", a); err != nil {
		t.Fatal(err)
	}
	b, err := s.LoadArchive(ctx, "main")
	if err != nil || b.Evals != 8 || len(b.Elites) != 1 || b.Elites[0].Genome.Reserve != 8 {
		t.Fatalf("archive %+v %v", b, err)
	}
	if _, err := s.LoadArchive(ctx, "nope"); err == nil {
		t.Fatal("missing archive loaded")
	}
}

func TestTrainingLock(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	rel, ok, err := s.TrainingLock(ctx)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok2, err := s.TrainingLock(ctx); err != nil || ok2 {
		t.Fatal("a second trainer got the lock", err)
	}
	rel()
	rel2, ok3, err := s.TrainingLock(ctx)
	if err != nil || !ok3 {
		t.Fatal("lock not released", err)
	}
	rel2()
}

// A paused job stops its worker, stays paused when the worker finishes it,
// and Resume queues it again from its games done.
func TestPauseResume(t *testing.T) {
	s := testDB(t)
	ctx := context.Background()
	id, err := s.AddJob(ctx, "p", JobParams{Seats: []string{"greedy", "random"}, Games: 10})
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := s.ClaimJob(ctx, "w1"); j == nil || j.ID != id {
		t.Fatal("not claimed")
	}
	s.JobGameDone(ctx, id)
	if err := s.PauseJob(ctx, id); err != nil {
		t.Fatal(err)
	}
	if stop, _ := s.JobGameDone(ctx, id); !stop || !s.JobStopped(ctx, id) {
		t.Fatal("pause not seen by the worker")
	}
	s.FinishJob(ctx, id, nil)
	if st := s.JobStatus(ctx, id); st != "paused" {
		t.Fatalf("finished paused job became %s", st)
	}
	if j, _ := s.ClaimJob(ctx, "w1"); j != nil {
		t.Fatal("a paused job was claimed")
	}
	if err := s.ResumeJob(ctx, id); err != nil {
		t.Fatal(err)
	}
	j, _ := s.ClaimJob(ctx, "w2")
	if j == nil || j.ID != id || j.GamesDone != 2 {
		t.Fatalf("resume: %+v", j)
	}
}
