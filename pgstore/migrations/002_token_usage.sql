-- LLM token usage per diplomacy turn (summed over the turn's requests).
ALTER TABLE turns
  ADD COLUMN prompt_tokens     int NOT NULL DEFAULT 0,
  ADD COLUMN completion_tokens int NOT NULL DEFAULT 0,
  ADD COLUMN cached_tokens     int NOT NULL DEFAULT 0,
  ADD COLUMN requests          int NOT NULL DEFAULT 0,
  ADD COLUMN latency_ms        int NOT NULL DEFAULT 0;
