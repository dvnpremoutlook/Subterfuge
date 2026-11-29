-- Self-made agents: the tactics network they share (one row per training
-- update) and the identities they write for themselves after each game.

CREATE TABLE nets (
  version    int PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  game_id    bigint REFERENCES games (id) ON DELETE SET NULL, -- the game this update learned from
  games      int NOT NULL DEFAULT 0,     -- games trained on so far
  data       jsonb,                      -- weights; kept for every 25th version and the latest
  metrics    jsonb NOT NULL DEFAULT '{}'
);

CREATE TABLE identities (
  game_id    bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  agent      text NOT NULL,
  text       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (game_id, agent)
);
CREATE INDEX identities_agent ON identities (agent, game_id DESC);
