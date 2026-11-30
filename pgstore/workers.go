package pgstore

import (
	"context"
	"time"
)

// WorkerStatus is what a worker reports about itself.
type WorkerStatus struct {
	Name     string
	JobID    int64 // 0 = idle
	Cores    int
	LLMURL   string
	LLMModel string
	LLMOK    bool
	LLMError string
	Checked  time.Time
}

// ReportWorker records a worker's heartbeat.
func (s *Store) ReportWorker(ctx context.Context, w WorkerStatus) error {
	var job any
	if w.JobID > 0 {
		job = w.JobID
	}
	var checked any
	if !w.Checked.IsZero() {
		checked = w.Checked
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO workers (name, seen_at, job_id, cores, llm_url, llm_model, llm_ok, llm_error, llm_checked_at)
		VALUES ($1, now(), $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (name) DO UPDATE SET seen_at = now(), job_id = EXCLUDED.job_id, cores = EXCLUDED.cores,
		llm_url = EXCLUDED.llm_url, llm_model = EXCLUDED.llm_model, llm_ok = EXCLUDED.llm_ok,
		llm_error = EXCLUDED.llm_error, llm_checked_at = EXCLUDED.llm_checked_at`,
		w.Name, job, w.Cores, w.LLMURL, w.LLMModel, w.LLMOK, w.LLMError, checked)
	return err
}
