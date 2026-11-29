-- Live RL: one row per decision group (candidates sampled from the model and
-- scored by playouts), and one row per trained LoRA adapter version.

CREATE TABLE adapters (
  version     int PRIMARY KEY,          -- v<version> in seat names
  created_at  timestamptz NOT NULL DEFAULT now(),
  base_model  text NOT NULL,
  parent      int REFERENCES adapters (version),
  groups_used int NOT NULL DEFAULT 0,
  steps       int NOT NULL DEFAULT 0,
  path        text NOT NULL DEFAULT '',  -- where the trainer saved it
  metrics     jsonb NOT NULL DEFAULT '{}'
);

CREATE TABLE rl_groups (
  id          bigserial PRIMARY KEY,
  game_id     bigint NOT NULL REFERENCES games (id) ON DELETE CASCADE,
  seat        int NOT NULL,
  t           real NOT NULL,
  agent       text NOT NULL,             -- e.g. llm-strategist@v3
  version     text NOT NULL DEFAULT '',  -- e.g. v3 ('' = before any adapter)
  prompt      jsonb NOT NULL,            -- chat messages the candidates answer
  candidates  jsonb NOT NULL,            -- [{text, reasoning, decision, error, reward, rewards, tokens...}]
  chosen      int NOT NULL,
  reward_mean real NOT NULL,
  reward_std  real NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  trained_in  int REFERENCES adapters (version)  -- adapter version that used this group
);
CREATE INDEX rl_groups_untrained ON rl_groups (id) WHERE trained_in IS NULL;
CREATE INDEX rl_groups_game ON rl_groups (game_id);
