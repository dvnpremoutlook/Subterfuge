-- Training checks (evaluation games) as their own rows: with one network
-- pair per agent, an update is 20 models, and the check belongs to the run.
CREATE TABLE evals (
  id         bigserial PRIMARY KEY,
  job_id     bigint REFERENCES jobs (id) ON DELETE CASCADE,
  games      int NOT NULL,   -- training games played in the run so far
  created_at timestamptz NOT NULL DEFAULT now(),
  data       jsonb NOT NULL  -- win/score shares, pacts, betrayals, per-agent wins (arena.SelfPlay.Evaluate)
);
CREATE INDEX evals_job ON evals (job_id, games);
