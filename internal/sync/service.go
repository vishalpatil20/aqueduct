package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
	"github.com/vishalpatil20/aqueduct/internal/store"
	"github.com/vishalpatil20/aqueduct/internal/telemetry"
)

// Config tunes sync execution concurrency and timeouts.
type Config struct {
	MaxConcurrent  int
	PageSize       int
	RequestTimeout time.Duration
}

// Service coordinates transactional job enqueueing and sync run execution.
type Service struct {
	store       *store.Store
	riverClient *river.Client[pgx.Tx]
	runner      *framework.Runner
	instruments *telemetry.Instruments
	logger      *slog.Logger
	cfg         Config
	sem         chan struct{}
	httpClient  *http.Client
}

// NewService constructs a sync orchestration Service.
func NewService(st *store.Store, instruments *telemetry.Instruments, logger *slog.Logger, cfg Config) *Service {
	if cfg.MaxConcurrent < 1 {
		cfg.MaxConcurrent = 4
	}
	if cfg.PageSize < 1 || cfg.PageSize > 100 {
		cfg.PageSize = 100
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       st,
		runner:      framework.NewRunner(framework.NewRateLimiter()),
		instruments: instruments,
		logger:      logger,
		cfg:         cfg,
		sem:         make(chan struct{}, cfg.MaxConcurrent),
		httpClient:  &http.Client{Timeout: cfg.RequestTimeout},
	}
}

// SetRiverClient attaches the initialized River client after workers are registered.
func (s *Service) SetRiverClient(client *river.Client[pgx.Tx]) {
	s.riverClient = client
}

// EnqueueSource creates a queued sync_runs row and inserts a River job in the
// same PostgreSQL transaction so a crash can never orphan a run.
func (s *Service) EnqueueSource(ctx context.Context, src store.Source, trigger string) (store.SyncRun, error) {
	if s.riverClient == nil {
		return store.SyncRun{}, fmt.Errorf("river client not initialized")
	}
	var run store.SyncRun
	err := s.store.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		run, err = s.store.CreateSyncRunTx(ctx, tx, src.WorkspaceID, src.ID, src.Connector, trigger, src.Checkpoint)
		if err != nil {
			return err
		}
		res, err := s.riverClient.InsertTx(ctx, tx, RunJobArgs{
			RunID:    run.ID,
			SourceID: src.ID,
		}, nil)
		if err != nil {
			return fmt.Errorf("insert river job: %w", err)
		}
		return s.store.SetSyncRunJobIDTx(ctx, tx, run.ID, res.Job.ID)
	})
	if err != nil {
		return store.SyncRun{}, err
	}
	return run, nil
}

// ExecuteRun performs a single sync run end to end. It returns a non-nil error
// only when the failure is retryable (so River retries transient failures).
func (s *Service) ExecuteRun(ctx context.Context, runID, sourceID string) error {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	start := time.Now()
	src, err := s.store.GetSourceByID(ctx, sourceID)
	if err != nil {
		_, _ = s.store.FailSyncRun(ctx, runID, 0, 0, string(connector.ErrKindNotFound), err.Error())
		return nil
	}
	if _, err := s.store.MarkSyncRunRunning(ctx, runID); err != nil {
		return err
	}

	conn, err := connector.New(src.Connector, connector.SourceSpec{
		ID:               src.ID,
		WorkspaceID:      src.WorkspaceID,
		Name:             src.Name,
		Connector:        src.Connector,
		CredentialsRef:   src.CredentialsRef,
		WebhookSecretRef: src.WebhookSecretRef,
		Config:           src.Config,
	}, s.httpClient)
	if err != nil {
		kind := string(connector.KindOf(err))
		_, _ = s.store.FailSyncRun(ctx, runID, 0, 0, kind, err.Error())
		s.recordRunOutcome(ctx, src.Connector, "failed", time.Since(start))
		return nil
	}

	sink := &storeSink{
		store:       s.store,
		src:         src,
		instruments: s.instruments,
	}

	res, runErr := s.runner.Run(ctx, framework.RunParams{
		SourceID:          src.ID,
		Connector:         conn,
		InitialCheckpoint: src.Checkpoint,
		PageSize:          s.cfg.PageSize,
		RequestTimeout:    s.cfg.RequestTimeout,
		Sink:              sink,
	})
	dur := time.Since(start)

	if runErr != nil {
		kind := string(connector.KindOf(runErr))
		_, _ = s.store.FailSyncRun(ctx, runID, res.RecordsUpserted, res.PagesFetched, kind, runErr.Error())
		s.recordRunOutcome(ctx, src.Connector, "failed", dur)
		s.logger.Warn("sync run failed",
			"run_id", runID,
			"source_id", sourceID,
			"connector", src.Connector,
			"error_kind", kind,
			"error", runErr,
			"records_upserted", res.RecordsUpserted,
			"pages_fetched", res.PagesFetched,
		)
		if connector.IsRetryable(runErr) {
			return runErr
		}
		return nil
	}

	if _, err := s.store.CompleteSyncRun(ctx, runID, res.RecordsUpserted, res.PagesFetched, res.FinalCheckpoint); err != nil {
		return err
	}
	s.recordRunOutcome(ctx, src.Connector, "succeeded", dur)
	s.logger.Info("sync run succeeded",
		"run_id", runID,
		"source_id", sourceID,
		"connector", src.Connector,
		"records_upserted", res.RecordsUpserted,
		"pages_fetched", res.PagesFetched,
		"duration_ms", dur.Milliseconds(),
	)
	return nil
}

func (s *Service) recordRunOutcome(ctx context.Context, connName, outcome string, dur time.Duration) {
	if s.instruments == nil {
		return
	}
	attrs := metric.WithAttributes(
		attribute.String("connector", connName),
		attribute.String("outcome", outcome),
	)
	s.instruments.SyncRunsTotal.Add(ctx, 1, attrs)
	s.instruments.SyncRunDuration.Record(ctx, dur.Seconds(), attrs)
}

type storeSink struct {
	store       *store.Store
	src         store.Source
	instruments *telemetry.Instruments
}

func (sk *storeSink) Upsert(ctx context.Context, records []connector.CanonicalRecord) (int64, error) {
	inputs := make([]store.UpsertRecordInput, 0, len(records))
	for _, r := range records {
		inputs = append(inputs, store.UpsertRecordInput{
			WorkspaceID: sk.src.WorkspaceID,
			SourceID:    sk.src.ID,
			Connector:   sk.src.Connector,
			Entity:      r.Entity,
			ExternalID:  r.ExternalID,
			Origin:      "sync",
			Payload:     r.Payload,
			OccurredAt:  r.OccurredAt,
		})
	}
	n, err := sk.store.UpsertRecordsBatch(ctx, inputs)
	if err != nil {
		return 0, err
	}
	if sk.instruments != nil {
		for _, r := range records {
			sk.instruments.RecordsUpserted.Add(ctx, 1, metric.WithAttributes(
				attribute.String("connector", sk.src.Connector),
				attribute.String("entity", r.Entity),
				attribute.String("origin", "sync"),
			))
		}
	}
	return n, nil
}

func (sk *storeSink) SaveCheckpoint(ctx context.Context, checkpoint json.RawMessage) error {
	return sk.store.SaveCheckpoint(ctx, sk.src.ID, checkpoint)
}

func (sk *storeSink) OnRateLimit(connectorName, sourceID string, rl *connector.RateLimit) {
	if sk.instruments == nil || rl == nil {
		return
	}
	sk.instruments.RateLimitRemaining.Record(context.Background(), int64(rl.Remaining), metric.WithAttributes(
		attribute.String("connector", connectorName),
		attribute.String("source_id", sourceID),
	))
}
