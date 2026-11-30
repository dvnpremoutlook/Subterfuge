-- Workers report in every few seconds: whether they're running, what they're
-- doing, and whether their LLM (the model server for the voice) answers.
-- The Runs page reads this to say when the LLM can be used.
CREATE TABLE workers (
  name       text PRIMARY KEY,
  seen_at    timestamptz NOT NULL DEFAULT now(),
  job_id     bigint,                -- job it's running, if any
  cores      int NOT NULL DEFAULT 0, -- training games at once
  llm_url    text NOT NULL DEFAULT '',
  llm_model  text NOT NULL DEFAULT '',
  llm_ok     boolean NOT NULL DEFAULT false,
  llm_error  text NOT NULL DEFAULT '',
  llm_checked_at timestamptz
);
