package store

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// MigrateRiver applies River's schema migrations using the pgxv5 driver.
func MigrateRiver(ctx context.Context, pool *pgxpool.Pool) error {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("create river migrator: %w", err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("run river migrations: %w", err)
	}
	return nil
}

// NewRiverClient builds a River client backed by the store's pgxpool.
func NewRiverClient(pool *pgxpool.Pool, workers *river.Workers, maxWorkers int, periodicJobs []*river.PeriodicJob, logger *slog.Logger) (*river.Client[pgx.Tx], error) {
	if maxWorkers < 1 {
		maxWorkers = 1
	}
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
		},
		Workers:      workers,
		PeriodicJobs: periodicJobs,
		Logger:       logger,
	})
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}
	return client, nil
}

// QueueDepth returns the number of available, scheduled, retryable, or running
// jobs in River's Postgres table for the aqueduct.queue.depth observable gauge.
func (s *Store) QueueDepth(ctx context.Context) (int64, error) {
	var count int64
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM river_job
		WHERE state IN ('available', 'running', 'retryable')
	`).Scan(&count)
	if err != nil {
		return 0, MapError(err)
	}
	return count, nil
}
