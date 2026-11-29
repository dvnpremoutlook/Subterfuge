-- Tidebound database. Written by the Go simulation (tideworker, tidesim -db,
-- tidetune -db); read by the SvelteKit UI in ui/. The UI only writes jobs.

CREATE TABLE archives (
  id          bigserial PRIMARY KEY,
  name        text NOT NULL UNIQUE,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  evals       int NOT NULL DEFAULT 0,
  data        jsonb NOT NULL              -- policy.Archive
);

-- A job is a batch of games requested by the UI (or anyone) and run by a worker.
CREATE TABLE jobs (
  id           bigserial PRIMARY KEY,
  created_at   timestamptz NOT NULL DEFAULT now(),
  status       text NOT NULL DEFAULT 'queued'
               CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
  label        text NOT NULL DEFAULT '',
  -- {"seats":[...], "games":n, "seed":n, "set":{"key":"value"}, "archive":"name",
  --  "frame_every_h":1, "variety":0.3, "reflect":false}
  params       jsonb NOT NULL,
  worker       text,
  started_at   timestamptz,
  finished_at  timestamptz,
  games_done   int NOT NULL DEFAULT 0,
  error        text
);
CREATE INDEX jobs_queued ON jobs (id) WHERE status = 'queued';

CREATE TABLE games (
  id           bigserial PRIMARY KEY,
  job_id       bigint REFERENCES jobs (id) ON DELETE SET NULL,
  seed         bigint NOT NULL,
  status       text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
  started_at   timestamptz NOT NULL DEFAULT now(),
  finished_at  timestamptz,
  hour         real NOT NULL DEFAULT 0,   -- game clock of the last flush
  max_hours    real NOT NULL,
  winner       int,                       -- seat; NULL while running or with no winner
  reason       text,
  config       jsonb NOT NULL,            -- engine.Config
  map          jsonb NOT NULL,            -- {"w","h","wrap","ports":[[x,y],...]}
  result       jsonb,                     -- engine.Result
  frame_every_h real NOT NULL DEFAULT 1,
  error        text
);
CREATE INDEX games_recent ON games (id DESC);
CREATE INDEX games_job ON games (job_id);

CREATE TABLE seats (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  seat     int NOT NULL,
  agent    text NOT NULL,                 -- identity used for reputations
  kind     text NOT NULL,                 -- bot | scripted | llm
  ore      real,                          -- final values, set when the game ends
  ports    int,
  alive    boolean,
  PRIMARY KEY (game_id, seat)
);
CREATE INDEX seats_agent ON seats (agent, game_id);

-- Compact replay frames (see pgstore/frame.go for the format).
CREATE TABLE frames (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  hour     real NOT NULL,
  data     json NOT NULL,
  PRIMARY KEY (game_id, hour)
);
ALTER TABLE frames ALTER COLUMN data SET COMPRESSION lz4;

CREATE TABLE events (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  seq      int NOT NULL,
  t        real NOT NULL,
  type     text NOT NULL,
  data     jsonb NOT NULL,
  PRIMARY KEY (game_id, seq)
);
CREATE INDEX events_type ON events (game_id, type);

CREATE TABLE messages (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  id       int NOT NULL,
  t        real NOT NULL,
  sender   int NOT NULL,
  recipient int NOT NULL,                 -- -1 = everyone
  kind     text NOT NULL,
  pact     int,
  text     text NOT NULL DEFAULT '',
  PRIMARY KEY (game_id, id)
);

-- Pacts are upserted as they change.
CREATE TABLE pacts (
  game_id      bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  id           int NOT NULL,
  a            int NOT NULL,              -- proposer seat
  b            int NOT NULL,
  hours        real NOT NULL,
  proposed_at  real NOT NULL,
  started_at   real NOT NULL DEFAULT 0,
  ends_at      real NOT NULL DEFAULT 0,
  status       text NOT NULL,
  broken_by    int NOT NULL DEFAULT -1,
  withdrawn_by int NOT NULL DEFAULT -1,
  PRIMARY KEY (game_id, id)
);

CREATE TABLE breaches (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  pact     int NOT NULL,
  t        real NOT NULL,
  by_seat  int NOT NULL,
  against  int NOT NULL,
  PRIMARY KEY (game_id, pact)
);

-- Every diplomacy decision of a diplomat seat (LLM or scripted).
CREATE TABLE turns (
  game_id   bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  idx       int NOT NULL,
  seat      int NOT NULL,
  t         real NOT NULL,
  brain     text NOT NULL,
  prompt    jsonb,                        -- chat messages sent to an LLM
  response  text,
  decision  jsonb,
  error     text,
  fallback  boolean NOT NULL DEFAULT false,
  PRIMARY KEY (game_id, idx)
);
CREATE INDEX turns_seat ON turns (game_id, seat, t);

CREATE TABLE reflections (
  game_id  bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  agent    text NOT NULL,
  text     text NOT NULL,
  PRIMARY KEY (game_id, agent)
);

-- Reputations, computed exactly like history.Profiles (pgstore tests check
-- the two agree). Only finished games count.
CREATE VIEW agent_profiles AS
WITH done AS (SELECT id, winner FROM games WHERE status = 'done'),
s AS (SELECT seats.* FROM seats JOIN done ON done.id = seats.game_id),
p AS (
  SELECT pacts.*, sa.agent AS agent_a, sb.agent AS agent_b,
         sbr.agent AS agent_breaker, sv.agent AS agent_victim, sw.agent AS agent_withdrawer
  FROM pacts JOIN done ON done.id = pacts.game_id
  JOIN seats sa ON sa.game_id = pacts.game_id AND sa.seat = pacts.a
  JOIN seats sb ON sb.game_id = pacts.game_id AND sb.seat = pacts.b
  LEFT JOIN seats sbr ON sbr.game_id = pacts.game_id AND sbr.seat = pacts.broken_by
  LEFT JOIN seats sv ON sv.game_id = pacts.game_id AND pacts.status = 'broken'
       AND sv.seat = CASE WHEN pacts.broken_by = pacts.a THEN pacts.b ELSE pacts.a END
  LEFT JOIN seats sw ON sw.game_id = pacts.game_id AND sw.seat = pacts.withdrawn_by
),
games_ AS (
  SELECT agent, count(*) AS games,
         count(*) FILTER (WHERE done.winner = s.seat) AS wins, max(s.game_id) AS last_game
  FROM s JOIN done ON done.id = s.game_id GROUP BY agent
),
proposed AS (SELECT agent_a AS agent, count(*) AS n FROM p GROUP BY 1),
accepted AS (SELECT agent_b AS agent, count(*) AS n FROM p WHERE status IN ('active', 'ended', 'broken') GROUP BY 1),
refused  AS (SELECT agent_b AS agent, count(*) AS n FROM p WHERE status = 'rejected' GROUP BY 1),
withdrawn AS (SELECT agent_withdrawer AS agent, count(*) AS n FROM p WHERE agent_withdrawer IS NOT NULL GROUP BY 1),
kept AS (
  SELECT agent, count(*) AS n FROM (
    SELECT agent_a AS agent FROM p WHERE status IN ('active', 'ended')
    UNION ALL SELECT agent_b FROM p WHERE status IN ('active', 'ended')
    UNION ALL SELECT agent_victim FROM p WHERE status = 'broken'
  ) k GROUP BY 1
),
broken AS (SELECT agent_breaker AS agent, count(*) AS n FROM p WHERE status = 'broken' GROUP BY 1),
betrayed AS (SELECT agent_victim AS agent, count(*) AS n FROM p WHERE status = 'broken' GROUP BY 1),
br AS (
  SELECT s.agent, count(DISTINCT breaches.game_id) AS break_games, avg(breaches.t) AS mean_breach_h
  FROM breaches JOIN s ON s.game_id = breaches.game_id AND s.seat = breaches.by_seat GROUP BY 1
),
msgs AS (
  SELECT s.agent, count(*) AS n FROM messages JOIN s ON s.game_id = messages.game_id AND s.seat = messages.sender GROUP BY 1
)
SELECT g.agent, g.games, g.wins, g.last_game,
       coalesce(proposed.n, 0) AS pacts_proposed, coalesce(accepted.n, 0) AS pacts_accepted,
       coalesce(refused.n, 0) AS pacts_refused, coalesce(kept.n, 0) AS pacts_kept,
       coalesce(broken.n, 0) AS pacts_broken, coalesce(withdrawn.n, 0) AS pacts_withdrawn,
       coalesce(betrayed.n, 0) AS times_betrayed, coalesce(br.break_games, 0) AS games_with_breach,
       round(coalesce(br.mean_breach_h, 0)::numeric, 1)::float8 AS mean_breach_h,
       coalesce(msgs.n, 0) AS messages_sent,
       round(((coalesce(kept.n, 0) + 1)::numeric / (coalesce(kept.n, 0) + coalesce(broken.n, 0) + 2)), 3)::float8 AS reliability,
       round(((coalesce(br.break_games, 0) + 1)::numeric / (g.games + 2)), 3)::float8 AS betray_rate,
       round((g.wins::numeric / g.games), 3)::float8 AS win_rate
FROM games_ g
LEFT JOIN proposed USING (agent) LEFT JOIN accepted USING (agent) LEFT JOIN refused USING (agent)
LEFT JOIN withdrawn USING (agent) LEFT JOIN kept USING (agent) LEFT JOIN broken USING (agent)
LEFT JOIN betrayed USING (agent) LEFT JOIN br USING (agent) LEFT JOIN msgs USING (agent);
