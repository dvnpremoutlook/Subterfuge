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

// agent-N's fixed persona (arena.AgentPersona): the scripted style its
// diplomacy network started from and is told it has.
const PERSONAS = ['loyal', 'opportunist', 'paranoid', 'strategist'];
export const agentPersona = (agent: string) => {
	const n = Number(agent.replace('agent-', ''));
	return Number.isInteger(n) && n >= 1 ? PERSONAS[(n - 1) % PERSONAS.length] : null;
};
