package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vishalpatil20/aqueduct/internal/migrations"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbURL := os.Getenv("AQUEDUCT_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set AQUEDUCT_TEST_DATABASE_URL to run Postgres integration tests")
	}

	// Ensure schema and River migrations are applied.
	src, err := iofs.New(migrations.FS(), ".")
	require.NoError(t, err)
	migURL := dbURL
	if len(migURL) > len("postgres://") && migURL[:len("postgres://")] == "postgres://" {
		migURL = "pgx5://" + migURL[len("postgres://"):]
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, migURL)
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}

	ctx := context.Background()
	st, err := New(ctx, dbURL, 1, 4)
	require.NoError(t, err)
	t.Cleanup(st.Close)

	require.NoError(t, MigrateRiver(ctx, st.Pool()))

	// Start each test with clean tables.
	_, err = st.Pool().Exec(ctx, `TRUNCATE TABLE sync_runs, records, sources, workspaces, river_job RESTART IDENTITY CASCADE`)
	require.NoError(t, err)
	return st
}

func TestWorkspacesAndAPIKeys(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	ws, plainKey, err := st.CreateWorkspace(ctx, "Acme", "acme")
	require.NoError(t, err)
	assert.True(t, VerifyAPIKey(plainKey, ws.APIKeyHash))
	assert.False(t, VerifyAPIKey(plainKey+"bad", ws.APIKeyHash))

	found, err := st.GetWorkspaceByAPIKeyHash(ctx, HashAPIKey(plainKey))
	require.NoError(t, err)
	assert.Equal(t, ws.ID, found.ID)

	updated, err := st.UpdateWorkspace(ctx, ws.ID, "Acme Updated")
	require.NoError(t, err)
	assert.Equal(t, "Acme Updated", updated.Name)

	// Duplicate slug maps to ErrConflict.
	_, _, err = st.CreateWorkspace(ctx, "Dup", "acme")
	assert.ErrorIs(t, err, ErrConflict)
}

func TestSourcesCheckpointsAndDueLocking(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	ws, _, err := st.CreateWorkspace(ctx, "Ops", "ops")
	require.NoError(t, err)

	src, err := st.CreateSource(ctx, CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             "gh-1",
		Connector:        "github",
		CredentialsRef:   "GITHUB_TOKEN",
		Config:           json.RawMessage(`{"owner":"o","repo":"r"}`),
		ScheduleInterval: 60,
		Enabled:          true,
	})
	require.NoError(t, err)

	// Checkpoint round-trip.
	cp := json.RawMessage(`{"issues":{"since":"2026-12-22T12:00:00Z"}}`)
	require.NoError(t, st.SaveCheckpoint(ctx, src.ID, cp))
	got, err := st.GetSource(ctx, ws.ID, src.ID)
	require.NoError(t, err)
	assert.JSONEq(t, string(cp), string(got.Checkpoint))
	assert.NotNil(t, got.LastSyncedAt)

	// Force next_sync_at into the past and verify ListDueSources claims and advances it.
	_, err = st.Pool().Exec(ctx, `UPDATE sources SET next_sync_at = now() - interval '10 seconds' WHERE id = $1`, src.ID)
	require.NoError(t, err)

	var claimed []Source
	err = st.WithTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		claimed, txErr = st.ListDueSources(ctx, tx, 10)
		return txErr
	})
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	assert.Equal(t, src.ID, claimed[0].ID)

	// Immediately calling ListDueSources again should return zero rows (next_sync_at advanced).
	err = st.WithTx(ctx, func(tx pgx.Tx) error {
		claimed, err = st.ListDueSources(ctx, tx, 10)
		return err
	})
	require.NoError(t, err)
	assert.Empty(t, claimed)
}

func TestRecordsIdempotentUpsertAndKeysetPagination(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	ws, _, err := st.CreateWorkspace(ctx, "Tenant", "tenant")
	require.NoError(t, err)
	src, err := st.CreateSource(ctx, CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             "src",
		Connector:        "github",
		CredentialsRef:   "TOK",
		ScheduleInterval: 0,
		Enabled:          false,
	})
	require.NoError(t, err)

	now := time.Now().UTC()
	batch := []UpsertRecordInput{
		{WorkspaceID: ws.ID, SourceID: src.ID, Connector: "github", Entity: "issues", ExternalID: "1", Origin: "sync", Payload: json.RawMessage(`{"title":"v1"}`), OccurredAt: &now},
		{WorkspaceID: ws.ID, SourceID: src.ID, Connector: "github", Entity: "issues", ExternalID: "2", Origin: "sync", Payload: json.RawMessage(`{"title":"two"}`), OccurredAt: &now},
		{WorkspaceID: ws.ID, SourceID: src.ID, Connector: "github", Entity: "issues", ExternalID: "3", Origin: "sync", Payload: json.RawMessage(`{"title":"three"}`), OccurredAt: &now},
	}
	n, err := st.UpsertRecordsBatch(ctx, batch)
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)

	// Re-upserting external_id="1" updates in place instead of creating a duplicate.
	_, err = st.UpsertRecord(ctx, UpsertRecordInput{
		WorkspaceID: ws.ID,
		SourceID:    src.ID,
		Connector:   "github",
		Entity:      "issues",
		ExternalID:  "1",
		Origin:      "webhook",
		Payload:     json.RawMessage(`{"title":"v2"}`),
	})
	require.NoError(t, err)

	// Keyset pagination: page size 2 returns 2 rows + hasMore=true; next page returns 1 row + hasMore=false.
	page1, hasMore, err := st.ListRecords(ctx, ListRecordsParams{WorkspaceID: ws.ID, Limit: 2})
	require.NoError(t, err)
	require.True(t, hasMore)
	require.Len(t, page1, 2)

	last := page1[len(page1)-1]
	page2, hasMore, err := st.ListRecords(ctx, ListRecordsParams{
		WorkspaceID:     ws.ID,
		CursorUpdatedAt: &last.UpdatedAt,
		CursorID:        last.ID,
		Limit:           2,
	})
	require.NoError(t, err)
	assert.False(t, hasMore)
	require.Len(t, page2, 1)

	// Total rows remain 3 (zero duplicates) and external_id="1" carries v2 from webhook.
	var total int
	require.NoError(t, st.Pool().QueryRow(ctx, `SELECT COUNT(*) FROM records WHERE workspace_id = $1`, ws.ID).Scan(&total))
	assert.Equal(t, 3, total)
	assert.Equal(t, "1", page1[0].ExternalID)
	assert.Equal(t, "webhook", page1[0].Origin)
	assert.JSONEq(t, `{"title":"v2"}`, string(page1[0].Payload))
}

func TestSyncRunsLifecycleAndQueueDepth(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	ws, _, err := st.CreateWorkspace(ctx, "Runs", "runs")
	require.NoError(t, err)
	src, err := st.CreateSource(ctx, CreateSourceInput{
		WorkspaceID:      ws.ID,
		Name:             "s",
		Connector:        "github",
		CredentialsRef:   "TOK",
		ScheduleInterval: 0,
		Enabled:          false,
	})
	require.NoError(t, err)

	var run SyncRun
	err = st.WithTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		run, txErr = st.CreateSyncRunTx(ctx, tx, ws.ID, src.ID, "github", "manual", json.RawMessage(`{}`))
		if txErr != nil {
			return txErr
		}
		return st.SetSyncRunJobIDTx(ctx, tx, run.ID, 42)
	})
	require.NoError(t, err)
	assert.Equal(t, "queued", run.Status)

	run, err = st.MarkSyncRunRunning(ctx, run.ID)
	require.NoError(t, err)
	assert.Equal(t, "running", run.Status)
	assert.NotNil(t, run.StartedAt)

	run, err = st.CompleteSyncRun(ctx, run.ID, 12, 2, json.RawMessage(`{"issues":{"since":"2026-12-24T00:00:00Z"}}`))
	require.NoError(t, err)
	assert.Equal(t, "succeeded", run.Status)
	assert.Equal(t, int64(12), run.RecordsUpserted)
	assert.Equal(t, 2, run.PagesFetched)

	depth, err := st.QueueDepth(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(0), depth)
}
