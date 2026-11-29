# Tidebound UI

SvelteKit + Tailwind, run with Bun. It reads the Postgres database the
simulation writes (see `pgstore/migrations`). Its only writes are to the job
queue: queuing and cancelling runs. Games run in separate worker processes
(`cmd/tideworker`).

```bash
bun install
```

```bash
TIDE_DB=postgres://tide@127.0.0.1:5432/tidebound bun run dev
```

Production build (Bun adapter):

```bash
bun run build && TIDE_DB=postgres://tide@127.0.0.1:5432/tidebound PORT=5173 bun ./build/index.js
```

| Route | What it shows |
|---|---|
| `/` | Counts, live games, recent results, top agents (refreshes every 3 s) |
| `/games` | All games, filterable by agent, status and run |
| `/games/[id]` | Replay or live view: map, scrubber, standings, chat, pacts, events, decisions |
| `/games/[id]/turns/[idx]` | One diplomacy decision: what the LLM saw, its tool calls, its decision |
| `/agents`, `/agents/[name]` | Reputations, rolling win rate, recent games, pact history, lessons |
| `/runs` | Queue a batch of games, watch progress, cancel or re-run |
| `/archive` | The tuning archive as a heatmap, with each elite's genome |

Replay frames use a compact format, defined in `pgstore/frame.go` and
mirrored in `src/lib/types.ts`. Change both together.
