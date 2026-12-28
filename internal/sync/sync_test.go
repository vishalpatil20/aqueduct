package sync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/connector"
	"github.com/vishalpatil20/aqueduct/internal/connector/framework"
	"github.com/vishalpatil20/aqueduct/internal/migrations"
	"github.com/vishalpatil20/aqueduct/internal/store"
)

// crashOnPage2Connector simulates a connector whose page 1 succeeds and commits
// its checkpoint, and whose page 2 fails mid-sync before recovering on retry.
type crashOnPage2Connector struct {
	failPage2 bool
}

func (c *crashOnPage2Connector) Name() string       { return "fake_drill" }
func (c *crashOnPage2Connector) Entities() []string { return []string{"issues"} }
func (c *crashOnPage2Connector) VerifyWebhook(context.Context, connector.WebhookRequest) ([]connector.CanonicalRecord, error) {
	return nil, nil
}
func (c *crashOnPage2Connector) List(_ context.Context, req connector.ListRequest) (connector.ListResponse, error) {
	t1 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)

	if req.Cursor == "page-2" {
		if c.failPage2 {
			// Non-retryable here so the unit test stops immediately right after failure
			// (mirrors a hard process kill before page 2 commits).
			return connector.ListResponse{}, &connector.Error{
				Kind:    connector.ErrKindAuth,
				Message: "simulated hard interruption on page 2",
			}
		}
		return connector.ListResponse{
			Records: []connector.CanonicalRecord{
				{Entity: "issues", ExternalID: "1003", OccurredAt: &t2, Payload: json.RawMessage(`{"title":"three"}`)},
				{Entity: "issues", ExternalID: "1004", OccurredAt: &t2, Payload: json.RawMessage(`{"title":"four"}`)},
			},
			NextCheckpoint: json.RawMessage(`{"since":"2026-12-24T16:00:00Z"}`),
			HasMore:        false,
		}, nil
	}

	// Page 1 returns 1001/1002 if checkpoint is empty, or only 1002 if resuming from 2026-12-22T12:00:00Z.
	var cp struct {
		Since string `json:"since"`
	}
	_ = json.Unmarshal(req.Checkpoint, &cp)
	recs := []connector.CanonicalRecord{
		{Entity: "issues", ExternalID: "1001", OccurredAt: &t1, Payload: json.RawMessage(`{"title":"one"}`)},
		{Entity: "issues", ExternalID: "1002", OccurredAt: &t1, Payload: json.RawMessage(`{"title":"two"}`)},
	}
	if cp.Since == "2026-12-22T12:00:00Z" {
		recs = recs[1:]
	}
	return connector.ListResponse{
		Records:        recs,
		NextCursor:     "page-2",
		NextCheckpoint: json.RawMessage(`{"since":"2026-12-22T12:00:00Z"}`),
		HasMore:        true,
	}, nil
}

type memSink struct {
	records    map[string]connector.CanonicalRecord
	checkpoint json.RawMessage
}

func (m *memSink) Upsert(_ context.Context, recs []connector.CanonicalRecord) (int64, error) {
	for _, r := range recs {
		m.records[r.Entity+":"+r.ExternalID] = r
	}
	return int64(len(recs)), nil
}

func (m *memSink) SaveCheckpoint(_ context.Context, cp json.RawMessage) error {
	m.checkpoint = append(json.RawMessage(nil), cp...)
	return nil
}

func (m *memSink) OnRateLimit(string, string, *connector.RateLimit) {}

// TestRunnerCheckpointSurvivesInterruptionAndResumesWithoutDuplicates turns the
// manual failure drill into a fast, deterministic unit test.
func TestRunnerCheckpointSurvivesInterruptionAndResumesWithoutDuplicates(t *testing.T) {
	runner := framework.NewRunner(nil)
	sink := &memSink{records: map[string]connector.CanonicalRecord{}}

	// Run 1: page 1 commits, page 2 fails mid-sync.
	res1, err := runner.Run(context.Background(), framework.RunParams{
		SourceID:          "src-drill",
		Connector:         &crashOnPage2Connector{failPage2: true},
		InitialCheckpoint: json.RawMessage(`{}`),
		PageSize:          2,
		RequestTimeout:    5 * time.Second,
		Sink:              sink,
	})
	require.Error(t, err)
	assert.Equal(t, int64(2), res1.RecordsUpserted)
	assert.Equal(t, 1, res1.PagesFetched)
	assert.JSONEq(t, `{"issues":{"since":"2026-12-22T12:00:00Z"}}`, string(sink.checkpoint))
	assert.Len(t, sink.records, 2)

	// Run 2: resume from the persisted checkpoint with page 2 now healthy.
	res2, err := runner.Run(context.Background(), framework.RunParams{
		SourceID:          "src-drill",
		Connector:         &crashOnPage2Connector{failPage2: false},
		InitialCheckpoint: sink.checkpoint,
		PageSize:          2,
		RequestTimeout:    5 * time.Second,
		Sink:              sink,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(3), res2.RecordsUpserted) // 1002 + 1003 + 1004
	assert.Equal(t, 2, res2.PagesFetched)
	assert.JSONEq(t, `{"issues":{"since":"2026-12-24T16:00:00Z"}}`, string(sink.checkpoint))
	assert.Len(t, sink.records, 4) // zero duplicates
}

// TestServiceExecuteRunCrashResumePostgres runs the full checkpoint-resume drill
// end-to-end against PostgreSQL 16 (requires AQUEDUCT_TEST_DATABASE_URL).
func TestServiceExecuteRunCrashResumePostgres(t *testing.T) {
	dbURL := os.Getenv("AQUEDUCT_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set AQUEDUCT_TEST_DATABASE_URL to run Postgres sync integration tests")
	}

	srcMig, err := iofs.New(migrations.FS(), ".")
	require.NoError(t, err)
	migURL := dbURL
	if len(migURL) > len("postgres://") && migURL[:len("postgres://")] == "postgres://" {
		migURL = "pgx5://" + migURL[len("postgres://"):]
	}
	m, err := migrate.NewWithSourceInstance("iofs", srcMig, migURL)
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}

	ctx := context.Background()
	st, err := store.New(ctx, dbURL, 1, 4)
	require.NoError(t, err)
	defer st.Close()
	require.NoError(t, store.MigrateRiver(ctx, st.Pool()))
	_, err = st.Pool().Exec(ctx, `TRUNCATE TABLE sync_runs, records, sources, workspaces, river_job RESTART IDENTITY CASCADE`)
	require.NoError(t, err)

	fake := &crashOnPage2Connector{failPage2: true}
	connector.Register("fake_drill_pg", func(_ connector.SourceSpec, _ *http.Client) (connector.Connector, error) {
		return fake, nil
	})

	ws, _, err := st.CreateWorkspace(ctx, "DrillWS", "drill-ws")
	require.NoError(t, err)
	src, err := st.CreateSource(ctx, store.CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             "drill-src",
		Connector:        "fake_drill_pg",
		CredentialsRef:   "UNUSED",
		ScheduleInterval: 0,
		Enabled:          false,
	})
	require.NoError(t, err)

	svc := NewService(st, nil, nil, Config{MaxConcurrent: 2, PageSize: 2, RequestTimeout: 5 * time.Second})

	// Run 1: fails on page 2, leaving page 1 records and checkpoint committed in Postgres.
	tx, err := st.Pool().Begin(ctx)
	require.NoError(t, err)
	run1, err := st.CreateSyncRunTx(ctx, tx, ws.ID, src.ID, "fake_drill_pg", "manual", src.Checkpoint)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	require.NoError(t, svc.ExecuteRun(ctx, run1.ID, src.ID)) // non-retryable failure recorded in sync_runs

	gotRun1, err := st.GetSyncRun(ctx, ws.ID, run1.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", gotRun1.Status)
	assert.Equal(t, int64(2), gotRun1.RecordsUpserted)

	afterCrashSrc, err := st.GetSource(ctx, ws.ID, src.ID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"issues":{"since":"2026-12-22T12:00:00Z"}}`, string(afterCrashSrc.Checkpoint))

	// Run 2: page 2 recovers; resumes from saved checkpoint with zero duplicates.
	fake.failPage2 = false
	tx2, err := st.Pool().Begin(ctx)
	require.NoError(t, err)
	run2, err := st.CreateSyncRunTx(ctx, tx2, ws.ID, src.ID, "fake_drill_pg", "retry", afterCrashSrc.Checkpoint)
	require.NoError(t, err)
	require.NoError(t, tx2.Commit(ctx))

	require.NoError(t, svc.ExecuteRun(ctx, run2.ID, src.ID))

	gotRun2, err := st.GetSyncRun(ctx, ws.ID, run2.ID)
	require.NoError(t, err)
	assert.Equal(t, "succeeded", gotRun2.Status)
	assert.Equal(t, int64(3), gotRun2.RecordsUpserted)
	assert.JSONEq(t, `{"issues":{"since":"2026-12-24T16:00:00Z"}}`, string(gotRun2.CheckpointAfter))

	var total, uniqueKeys int
	require.NoError(t, st.Pool().QueryRow(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT (workspace_id, source_id, entity, external_id))
		FROM records WHERE source_id = $1
	`, src.ID).Scan(&total, &uniqueKeys))
	assert.Equal(t, 4, total)
	assert.Equal(t, 4, uniqueKeys)
}

// TestRiverRescuesStuckSyncJobAfterCrash verifies that River's rescuer
// automatically reclaims a running sync.run job orphaned by a hard-killed
// worker, resumes from the persisted page-1 checkpoint, and finishes with
// zero duplicate records.
func TestRiverRescuesStuckSyncJobAfterCrash(t *testing.T) {
	dbURL := os.Getenv("AQUEDUCT_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set AQUEDUCT_TEST_DATABASE_URL to run Postgres sync integration tests")
	}

	ctx := context.Background()
	st, err := store.New(ctx, dbURL, 1, 4)
	require.NoError(t, err)
	defer st.Close()
	require.NoError(t, store.MigrateRiver(ctx, st.Pool()))
	_, err = st.Pool().Exec(ctx, `TRUNCATE TABLE sync_runs, records, sources, workspaces, river_job RESTART IDENTITY CASCADE`)
	require.NoError(t, err)

	connector.Register("fake_rescue_pg", func(_ connector.SourceSpec, _ *http.Client) (connector.Connector, error) {
		return &crashOnPage2Connector{failPage2: false}, nil
	})

	ws, _, err := st.CreateWorkspace(ctx, "RescueWS", "rescue-ws")
	require.NoError(t, err)
	src, err := st.CreateSource(ctx, store.CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             "rescue-src",
		Connector:        "fake_rescue_pg",
		CredentialsRef:   "UNUSED",
		ScheduleInterval: 0,
		Enabled:          false,
	})
	require.NoError(t, err)

	// Seed the exact post-SIGKILL state: page 1 rows + checkpoint already persisted,
	// sync_runs still "running", and river_job stuck in "running" from a dead worker.
	t1 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	_, err = st.UpsertRecordsBatch(ctx, []store.UpsertRecordInput{
		{WorkspaceID: ws.ID, SourceID: src.ID, Connector: "fake_rescue_pg", Entity: "issues", ExternalID: "1001", Origin: "sync", Payload: json.RawMessage(`{"title":"one"}`), OccurredAt: &t1},
		{WorkspaceID: ws.ID, SourceID: src.ID, Connector: "fake_rescue_pg", Entity: "issues", ExternalID: "1002", Origin: "sync", Payload: json.RawMessage(`{"title":"two"}`), OccurredAt: &t1},
	})
	require.NoError(t, err)
	require.NoError(t, st.SaveCheckpoint(ctx, src.ID, json.RawMessage(`{"issues":{"since":"2026-12-22T12:00:00Z"}}`)))

	tx, err := st.Pool().Begin(ctx)
	require.NoError(t, err)
	run, err := st.CreateSyncRunTx(ctx, tx, ws.ID, src.ID, "fake_rescue_pg", "manual", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	_, err = st.MarkSyncRunRunning(ctx, run.ID)
	require.NoError(t, err)

	argsJSON, err := json.Marshal(RunJobArgs{RunID: run.ID, SourceID: src.ID})
	require.NoError(t, err)
	var stuckJobID int64
	err = st.Pool().QueryRow(ctx, `
		INSERT INTO river_job (args, attempt, attempted_at, attempted_by, created_at, kind, max_attempts, priority, queue, scheduled_at, state)
		VALUES ($1, 1, now() - interval '30 seconds', ARRAY['dead-worker-pid'], now() - interval '30 seconds', 'sync.run', 5, 1, 'default', now() - interval '30 seconds', 'running')
		RETURNING id
	`, argsJSON).Scan(&stuckJobID)
	require.NoError(t, err)

	svc := NewService(st, nil, nil, Config{MaxConcurrent: 2, PageSize: 2, RequestTimeout: 5 * time.Second})
	workers := river.NewWorkers()
	river.AddWorker(workers, &RunWorker{Service: svc})

	riverClient, err := store.NewRiverClientWithTimeouts(st.Pool(), workers, 2, nil, nil, 1*time.Second, 2*time.Second)
	require.NoError(t, err)
	svc.SetRiverClient(riverClient)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	require.NoError(t, riverClient.Start(runCtx))
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = riverClient.Stop(stopCtx)
	}()

	// Poll until River rescues the stuck job, finishes the sync run, and marks the job completed.
	var jobState string
	var jobAttempt int
	require.Eventually(t, func() bool {
		got, gErr := st.GetSyncRun(ctx, ws.ID, run.ID)
		if gErr != nil || got.Status != "succeeded" {
			return false
		}
		if qErr := st.Pool().QueryRow(ctx, `SELECT state, attempt FROM river_job WHERE id = $1`, stuckJobID).Scan(&jobState, &jobAttempt); qErr != nil {
			return false
		}
		return jobState == "completed"
	}, 20*time.Second, 200*time.Millisecond, "expected River rescuer to reclaim and complete stuck sync.run job")

	assert.Equal(t, "completed", jobState)
	assert.GreaterOrEqual(t, jobAttempt, 2)

	var total, uniqueKeys int
	require.NoError(t, st.Pool().QueryRow(ctx, `
		SELECT COUNT(*), COUNT(DISTINCT (workspace_id, source_id, entity, external_id))
		FROM records WHERE source_id = $1
	`, src.ID).Scan(&total, &uniqueKeys))
	assert.Equal(t, 4, total)
	assert.Equal(t, 4, uniqueKeys)
}
