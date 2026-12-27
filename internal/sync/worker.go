package sync

import (
	"context"

	"github.com/riverqueue/river"
)

// RunJobArgs defines the payload for the durable sync.run River job kind.
type RunJobArgs struct {
	RunID    string `json:"run_id"`
	SourceID string `json:"source_id"`
}

func (RunJobArgs) Kind() string { return "sync.run" }

// InsertOpts configures sensible defaults for sync.run jobs.
func (RunJobArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 5,
		Queue:       river.QueueDefault,
	}
}

// RunWorker executes queued sync.run jobs.
type RunWorker struct {
	river.WorkerDefaults[RunJobArgs]
	Service *Service
}

// Work executes one sync.run job.
func (w *RunWorker) Work(ctx context.Context, job *river.Job[RunJobArgs]) error {
	return w.Service.ExecuteRun(ctx, job.Args.RunID, job.Args.SourceID)
}
