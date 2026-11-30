-- A job can be paused from the Runs page: the worker stops it after the game
-- in progress (networks are saved every update), and Resume queues it again
-- to continue from its games done.
ALTER TABLE jobs DROP CONSTRAINT jobs_status_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_status_check
  CHECK (status IN ('queued', 'running', 'paused', 'done', 'failed', 'cancelled'));
