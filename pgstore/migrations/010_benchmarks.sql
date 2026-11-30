-- Benchmarks: paired-seed matches between two lineups of agent networks
-- (arena.Benchmark), at the end of a training run or by hand (tideworker -bench).
CREATE TABLE benchmarks (
  id         bigserial PRIMARY KEY,
  job_id     bigint REFERENCES jobs (id) ON DELETE CASCADE, -- NULL when run by hand
  created_at timestamptz NOT NULL DEFAULT now(),
  a          text NOT NULL,  -- e.g. "v4600 (end of run)"
  b          text NOT NULL,  -- e.g. "v4295 (start of run)"
  games      int NOT NULL,
  data       jsonb NOT NULL  -- arena.BenchResult
);
CREATE INDEX benchmarks_job ON benchmarks (job_id, id);
