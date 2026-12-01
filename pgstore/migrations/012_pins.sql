-- Pinned network versions keep their weights forever (normally only the
-- latest version and every 250th keep them), and a training job remembers
-- the version it started from, so a paused and resumed run still measures
-- against its true start.
ALTER TABLE nets ADD COLUMN pinned boolean NOT NULL DEFAULT false;
ALTER TABLE jobs ADD COLUMN start_version int;
