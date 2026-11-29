package history

import (
	"path/filepath"
	"testing"

	"tidebound/engine"
)

func rec(id string) *Record {
	return &Record{ID: id,
		Seats:  []Seat{{0, "fox", "llm"}, {1, "owl", "scripted"}, {2, "ox", "bot"}},
		Result: &engine.Result{Winner: 0},
		Pacts: []engine.Pact{
			{ID: 1, A: 0, B: 1, Status: engine.PactBroken, BrokenBy: 0, Withdrawn: engine.None},
			{ID: 2, A: 1, B: 2, Status: engine.PactEnded, BrokenBy: engine.None, Withdrawn: 2},
			{ID: 3, A: 2, B: 0, Status: engine.PactRejected, BrokenBy: engine.None, Withdrawn: engine.None},
		},
		Breaches:    []Breach{{Pact: 1, T: 100, By: 0, Against: 1}},
		Messages:    []engine.Message{{From: 0}, {From: 0}, {From: 1}},
		Reflections: map[string]string{"fox": "lesson " + id},
	}
}

func TestProfilesAndStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := rec("a")
	b := rec("b")
	b.Breaches[0].T = 200
	for _, r := range []*Record{a, b} {
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	s2, err := Open(dir) // reload from disk
	if err != nil || len(s2.Records()) != 2 {
		t.Fatalf("reload: %v %d", err, len(s2.Records()))
	}
	fox, owl, ox := s2.Profile("fox"), s2.Profile("owl"), s2.Profile("ox")
	if fox.Games != 2 || fox.Wins != 2 || fox.Broken != 2 || fox.MeanBreachH != 150 || fox.Messages != 4 || fox.Refused != 2 {
		t.Fatalf("fox %+v", fox)
	}
	if owl.BetrayedBy != 2 || owl.Kept != 4 || owl.Broken != 0 || owl.Accepted != 2 {
		t.Fatalf("owl %+v", owl)
	}
	if ox.Withdrawn != 2 || ox.Kept != 2 {
		t.Fatalf("ox %+v", ox)
	}
	if fox.Reliability != 0.25 || fox.BreakGames != 2 || fox.BetrayRate != 0.75 { // (0+1)/(0+2+2), (2+1)/(2+2)
		t.Fatalf("fox reliability %v betray %v", fox.Reliability, fox.BetrayRate)
	}
	if owl.BetrayRate != 0.25 {
		t.Fatalf("owl betray rate %v", owl.BetrayRate)
	}
	if l := s2.Lessons("fox", 5); len(l) != 2 || l[0] != "lesson b" {
		t.Fatalf("lessons %v", l)
	}
	if _, err := Open(filepath.Join(dir, "games.jsonl", "x")); err == nil {
		t.Fatal("expected error for a file path as dir")
	}
}
