package diplomat

import "tidebound/history"

// Undecided is the label of an agent with too little history to have a
// persona yet. Its diplomacy hint is the strategist's (play to win).
const Undecided = "forming"

// PersonaMinGames is how many recent games an agent needs before its
// behaviour gives it a persona.
const PersonaMinGames = 20

// AcceptRate is how often the agent accepted pacts others offered it
// (0.5 with no offers yet).
func AcceptRate(p history.Profile) float64 {
	return (float64(p.Accepted) + 1) / (float64(p.Accepted+p.Refused) + 2)
}

// PersonaOf names an agent's persona from how it has actually played, not
// from a fixed label:
//
//   - opportunist: breaks pacts in 40% or more of its games;
//   - loyal: keeps 75% or more of its pacts and breaks them in under 15% of games;
//   - paranoid: turns down most pacts it is offered (accepts under 35%);
//   - strategist: anything in between;
//   - forming: fewer than PersonaMinGames games so far.
//
// UI mirrors this in ui/src/lib/seats.ts (personaOf).
func PersonaOf(p history.Profile) string {
	switch {
	case p.Games < PersonaMinGames:
		return Undecided
	case p.BetrayRate >= 0.4:
		return "opportunist"
	case p.Reliability >= 0.75 && p.BetrayRate < 0.15:
		return "loyal"
	case AcceptRate(p) < 0.35:
		return "paranoid"
	default:
		return "strategist"
	}
}

// HintPersona is the scripted persona whose choices are an agent's
// diplomacy hint: its behavioural persona, or the strategist while forming.
func HintPersona(persona string) string {
	if Personas[persona] == "" {
		return "strategist"
	}
	return persona
}
