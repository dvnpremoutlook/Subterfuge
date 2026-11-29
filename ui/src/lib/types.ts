// Row and frame types. The frame format is defined in pgstore/frame.go.

export type GameStatus = 'running' | 'done' | 'failed';

export interface MapInfo {
	w: number;
	h: number;
	wrap: boolean;
	ports: [number, number][];
	names: string[];
}

/** [owner, crew, shield, kind (0 shipyard, 1 reactor, 2 rig), shield_on] */
export type FramePort = [number, number, number, number, number];
/** [id, owner, x, y, crew, target_port, target_ship, gift, eta_h, specialists] */
export type FrameShip = [number, number, number, number, number, number, number, number, number, number];
/** [ore, ports, ore_rate, alive] */
export type FramePlayer = [number, number, number, number];

export interface Frame {
	t: number;
	ports: FramePort[];
	ships: FrameShip[];
	players: FramePlayer[];
	specs?: Record<string, [string, number, number][]>;
}

export interface Seat {
	seat: number;
	agent: string;
	kind: 'bot' | 'scripted' | 'llm';
	ore: number | null;
	ports: number | null;
	alive: boolean | null;
}

export interface GameRow {
	id: number;
	job_id: number | null;
	job_label: string | null;
	seed: string;
	status: GameStatus;
	started_at: string;
	finished_at: string | null;
	hour: number;
	max_hours: number;
	winner: number | null;
	reason: string | null;
	error: string | null;
}

export interface Message {
	id: number;
	t: number;
	sender: number;
	recipient: number;
	kind: string;
	pact: number | null;
	text: string;
}

export interface Pact {
	id: number;
	a: number;
	b: number;
	hours: number;
	proposed_at: number;
	started_at: number;
	ends_at: number;
	status: string;
	broken_by: number;
	withdrawn_by: number;
}

export interface GameEvent {
	seq: number;
	t: number;
	type: string;
	data: Record<string, unknown>;
}

export interface Profile {
	agent: string;
	games: number;
	wins: number;
	win_rate: number;
	betray_rate: number;
	reliability: number;
	pacts_proposed: number;
	pacts_accepted: number;
	pacts_refused: number;
	pacts_kept: number;
	pacts_broken: number;
	pacts_withdrawn: number;
	times_betrayed: number;
	games_with_breach: number;
	mean_breach_h: number;
	messages_sent: number;
	last_game: number;
}

export interface TurnMeta {
	idx: number;
	seat: number;
	t: number;
	brain: string;
	error: boolean;
	fallback: boolean;
	llm: boolean;
	stance: string | null;
	betray: number;
	/** Relation updates the decision made (self-made agents), or null. */
	relations: { player: number; trust?: number; fear?: number; hostility?: number; betray?: boolean }[] | null;
	prompt_tokens: number;
	completion_tokens: number;
	cached_tokens: number;
	latency_ms: number;
}

export interface Feed {
	turns: TurnMeta[];
	game: Pick<GameRow, 'status' | 'hour' | 'winner' | 'reason' | 'error'>;
	frames: Frame[];
	orders: { chunk: number; data: unknown[] }[];
	events: GameEvent[];
	messages: Message[];
	pacts: Pact[];
}
