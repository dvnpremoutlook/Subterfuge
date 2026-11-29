// Seat colours: the validated categorical palette, dark steps, in fixed
// order. Seats 9 and 10 reuse slots 1-2 and are drawn with a dashed ring.
export const SEAT_COLORS = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef', '#eb6263'];
export const DORMANT = '#4a5a6a';

export const seatColor = (seat: number) => (seat < 0 ? DORMANT : SEAT_COLORS[seat % SEAT_COLORS.length]);
export const seatDashed = (seat: number) => seat >= SEAT_COLORS.length;

// Mirrors arena.Roster.Names(); the worker rejects unknown names anyway.
export const PERSONAS = ['loyal', 'opportunist', 'paranoid', 'strategist'];
export const SEAT_NAMES = [
	'greedy',
	'greedy-aggro',
	'greedy-miner',
	'random',
	'passive',
	'tuned',
	'tuned-mix',
	'ranked',
	...PERSONAS.map((p) => `dip-${p}`),
	...PERSONAS.map((p) => `llm-${p}`)
];

export const kindOf = (agent: string) =>
	agent.startsWith('llm-') ? 'llm' : agent.startsWith('dip-') ? 'scripted' : 'bot';
