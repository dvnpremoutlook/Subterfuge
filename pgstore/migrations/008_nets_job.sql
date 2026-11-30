-- Which job each network update came from, so the Learning page can show
-- one training run at a time (and ignore data from earlier setups).
ALTER TABLE nets ADD COLUMN job_id bigint REFERENCES jobs (id) ON DELETE SET NULL;
CREATE INDEX nets_job ON nets (job_id, model, version);
