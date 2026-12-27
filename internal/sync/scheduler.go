package sync

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/vishalpatil20/aqueduct/internal/store"
)

// ScheduleTickArgs triggers a scan for due sources and enqueues them.
type ScheduleTickArgs struct{}

func (ScheduleTickArgs) Kind() string { return "sync.schedule_tick" }

// SchedulerWorker scans enabled sources due for a scheduled sync and inserts
// both the sync_runs row and sync.run job transactionally.
type SchedulerWorker struct {
	river.WorkerDefaults[ScheduleTickArgs]
	Store       *store.Store
	RiverClient *river.Client[pgx.Tx]
	Logger      *slog.Logger
	BatchSize   int
}

// Work finds due sources with FOR UPDATE SKIP LOCKED and enqueues their jobs.
func (w *SchedulerWorker) Work(ctx context.Context, _ *river.Job[ScheduleTickArgs]) error {
	limit := w.BatchSize
	if limit <= 0 {
		limit = 50
	}
	return w.Store.WithTx(ctx, func(tx pgx.Tx) error {
		due, err := w.Store.ListDueSources(ctx, tx, limit)
		if err != nil {
			return err
		}
		for _, src := range due {
			run, err := w.Store.CreateSyncRunTx(ctx, tx, src.WorkspaceID, src.ID, src.Connector, "schedule", src.Checkpoint)
			if err != nil {
				return err
			}
			res, err := w.RiverClient.InsertTx(ctx, tx, RunJobArgs{
				RunID:    run.ID,
				SourceID: src.ID,
			}, nil)
			if err != nil {
				return err
			}
			if err := w.Store.SetSyncRunJobIDTx(ctx, tx, run.ID, res.Job.ID); err != nil {
				return err
			}
			if w.Logger != nil {
				w.Logger.Info("enqueued scheduled sync", "source_id", src.ID, "run_id", run.ID, "connector", src.Connector)
			}
		}
		return nil
	})
}

// NewPeriodicSchedule returns the River periodic job that ticks every 30 seconds.
func NewPeriodicSchedule() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(30*time.Second),
		func() (river.JobArgs, *river.InsertOpts) {
			return ScheduleTickArgs{}, &river.InsertOpts{
				MaxAttempts: 2,
				Queue:       river.QueueDefault,
			}
		},
		&river.PeriodicJobOpts{RunOnStart: true},
	)
}
