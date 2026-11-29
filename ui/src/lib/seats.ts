// Seat colours: the validated categorical palette, dark steps, in fixed
// order. Seats 9 and 10 reuse slots 1-2 and are drawn with a dashed ring.
export const SEAT_COLORS = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef', '#eb6263'];
export const DORMANT = '#4a5a6a';

export const seatColor = (seat: number) => (seat < 0 ? DORMANT : SEAT_COLORS[seat % SEAT_COLORS.length]);
export const seatDashed = (seat: number) => seat >= SEAT_COLORS.length;

// Seats the UI offers: diplomats only (scripted dip-* and LLM llm-*). The
// policy-only bots (greedy, random, tuned, ...) still exist in the Go roster
// for tests and tuning, but runs queued here always talk.
export const PERSONAS = ['loyal', 'opportunist', 'paranoid', 'strategist'];
export const SEAT_NAMES = [...PERSONAS.map((p) => `dip-${p}`), ...PERSONAS.map((p) => `llm-${p}`)];

/** Accepts SEAT_NAMES plus versioned LLM seats: llm-<persona>@base or @v<N>. */
export const isSeatName = (n: string) =>
	SEAT_NAMES.includes(n) || new RegExp(`^llm-(${PERSONAS.join('|')})@(base|v\\d+)$`).test(n);

export const kindOf = (agent: string) =>
	agent.startsWith('llm-') ? 'llm' : agent.startsWith('dip-') ? 'scripted' : 'bot';
