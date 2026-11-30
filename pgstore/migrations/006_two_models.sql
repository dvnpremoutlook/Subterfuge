-- Two trained models share the nets table: tactics (subs, hires, rigs) and
-- diplomacy (pacts, betrayals, how to regard each player). Versions count
-- per model.
ALTER TABLE nets ADD COLUMN model text NOT NULL DEFAULT 'tactics';
ALTER TABLE nets DROP CONSTRAINT nets_pkey;
ALTER TABLE nets ADD PRIMARY KEY (model, version);
-- Weights from before PPO and the diplomacy model don't load any more; keep
-- their metrics for the record.
UPDATE nets SET data = NULL;
