package diplomat

import (
	"testing"

	"tidebound/history"
)

func TestPersonaFromBehaviour(t *testing.T) {
	prof := func(games, breachGames, kept, broken, accepted, refused int) history.Profile {
		return history.Profile{Games: games, Kept: kept, Broken: broken, Accepted: accepted, Refused: refused,
			BetrayRate:  float64(breachGames+1) / float64(games+2),
			Reliability: float64(kept+1) / float64(kept+broken+2)}
	}
	cases := []struct {
		p    history.Profile
		want string
	}{
		{prof(5, 5, 0, 9, 1, 0), Undecided},
		{prof(100, 60, 20, 70, 50, 10), "opportunist"},
		{prof(100, 5, 80, 5, 40, 20), "loyal"},
		{prof(100, 20, 30, 20, 5, 40), "paranoid"},
		{prof(100, 25, 40, 30, 30, 30), "strategist"},
	}
	for _, c := range cases {
		if got := PersonaOf(c.p); got != c.want {
			t.Errorf("%+v: got %s, want %s", c.p, got, c.want)
		}
	}
	if HintPersona(Undecided) != "strategist" || HintPersona("loyal") != "loyal" {
		t.Fatal("hint persona")
	}
}
