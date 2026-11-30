package engine

import "testing"

// Hand-worked fights from spec/rules.md (R-COMBAT-*, R-SPEC-*).
func TestPredictPortFight(t *testing.T) {
	cases := []struct {
		name     string
		att      int
		ak       []string
		def      int
		dk       []string
		shieldOn bool
		shield   float64
		win      bool
		attLeft  int
		defLeft  int
	}{
		{"crew only", 20, nil, 10, nil, false, 0, true, 10, 0},
		{"tie holds the port", 10, nil, 10, nil, false, 0, false, 0, 0},
		{"shield absorbs", 20, nil, 5, nil, true, 10, true, 5, 0},
		{"gunner kills 8", 15, []string{SpGunner}, 20, nil, false, 0, true, 3, 0},
		{"marine stops the gunner", 15, []string{SpGunner}, 20, []string{SpMarine}, false, 0, false, 0, 5},
		{"breacher: 2 shield per crew", 12, []string{SpBreacher}, 5, nil, true, 10, true, 2, 0},
		{"defending gunner", 20, nil, 15, []string{SpGunner}, false, 0, false, 0, 3},
		{"two gunners stack", 10, []string{SpGunner, SpGunner}, 20, nil, false, 0, true, 6, 0},
	}
	for _, c := range cases {
		f := PredictPortFight(c.att, c.ak, c.def, c.dk, c.shieldOn, c.shield)
		if f.AttackerWins != c.win || f.AttackerLeft != c.attLeft || f.DefenderLeft != c.defLeft {
			t.Errorf("%s: got %+v", c.name, f)
		}
	}
}

func TestCrewToTake(t *testing.T) {
	if n := CrewToTake(nil, 10, nil, false, 0, 200); n != 11 {
		t.Fatalf("crew only: %d", n)
	}
	// the gunner leaves 12 against 12: a tie the side with a free specialist wins (R-COMBAT-5)
	if n := CrewToTake([]string{SpGunner}, 20, nil, false, 0, 200); n != 12 {
		t.Fatalf("with a gunner: %d", n)
	}
	if n := CrewToTake(nil, 500, nil, false, 0, 200); n != 201 {
		t.Fatalf("beyond the limit: %d", n)
	}
}
