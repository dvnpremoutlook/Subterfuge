// Seat colours: the validated categorical palette, dark steps, in fixed
// order. Seats 9 and 10 reuse slots 1-2 and are drawn with a dashed ring.
export const SEAT_COLORS = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef', '#eb6263'];
export const DORMANT = '#4a5a6a';

export const seatColor = (seat: number) => (seat < 0 ? DORMANT : SEAT_COLORS[seat % SEAT_COLORS.length]);
export const seatDashed = (seat: number) => seat >= SEAT_COLORS.length;

// The ten self-made agents. Every run seats all of them: the LLM talks and
// keeps each agent's view of the others, the shared tactics network plays.
export const AGENTS = Array.from({ length: 10 }, (_, i) => `agent-${i + 1}`);

// Older runs may hold scripted (dip-*) or persona LLM (llm-*) seats.
export const kindOf = (agent: string) =>
	agent.startsWith('agent-') ? 'agent' : agent.startsWith('llm-') ? 'llm' : agent.startsWith('dip-') ? 'scripted' : 'bot';

// An agent's persona, read from how it has played (mirrors
// diplomat.PersonaOf in Go): nobody is assigned one.
//   betray: share of games in which it broke a pact (smoothed)
//   reliable: share of its pacts it kept (smoothed)
//   accept: share of offered pacts it accepted (smoothed)
export type Behaviour = { games: number; betray: number; reliable: number; accept: number };
export const PERSONA_MIN_GAMES = 20;
export const personaOf = (b: Behaviour | null | undefined): string => {
	if (!b || b.games < PERSONA_MIN_GAMES) return 'forming';
	if (b.betray >= 0.4) return 'opportunist';
	if (b.reliable >= 0.75 && b.betray < 0.15) return 'loyal';
	if (b.accept < 0.35) return 'paranoid';
	return 'strategist';
};
// a one-line reason for the label
export const behaviourLine = (b: Behaviour) =>
	`over ${b.games} games: breaks a pact in ${Math.round(b.betray * 100)}% of games, keeps ${Math.round(b.reliable * 100)}% of pacts, accepts ${Math.round(b.accept * 100)}% of offers`;
