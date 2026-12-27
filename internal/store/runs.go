package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// SyncRun tracks the lifecycle of a single connector sync execution.
type SyncRun struct {
	ID               string          `json:"id"`
	WorkspaceID      string          `json:"workspace_id"`
	SourceID         string          `json:"source_id"`
	Connector        string          `json:"connector"`
	Trigger          string          `json:"trigger"`
	Status           string          `json:"status"`
	RecordsUpserted  int64           `json:"records_upserted"`
	PagesFetched     int             `json:"pages_fetched"`
	CheckpointBefore json.RawMessage `json:"checkpoint_before,omitempty"`
	CheckpointAfter  json.RawMessage `json:"checkpoint_after,omitempty"`
	ErrorMessage     string          `json:"error_message,omitempty"`
	ErrorKind        string          `json:"error_kind,omitempty"`
	RiverJobID       *int64          `json:"river_job_id,omitempty"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	FinishedAt       *time.Time      `json:"finished_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
}

const runCols = `id, workspace_id, source_id, connector, trigger, status, records_upserted, pages_fetched, checkpoint_before, checkpoint_after, error_message, error_kind, river_job_id, started_at, finished_at, created_at`

func scanRun(row pgx.Row) (SyncRun, error) {
	var r SyncRun
	err := row.Scan(
		&r.ID, &r.WorkspaceID, &r.SourceID, &r.Connector, &r.Trigger, &r.Status,
		&r.RecordsUpserted, &r.PagesFetched, &r.CheckpointBefore, &r.CheckpointAfter,
		&r.ErrorMessage, &r.ErrorKind, &r.RiverJobID, &r.StartedAt, &r.FinishedAt, &r.CreatedAt,
	)
	if err != nil {
		return SyncRun{}, MapError(err)
	}
	return r, nil
}

// CreateSyncRunTx creates a queued sync_runs row inside an existing transaction.
func (s *Store) CreateSyncRunTx(ctx context.Context, tx pgx.Tx, workspaceID, sourceID, connector, trigger string, checkpointBefore json.RawMessage) (SyncRun, error) {
	if len(checkpointBefore) == 0 {
		checkpointBefore = json.RawMessage(`{}`)
	}
	row := tx.QueryRow(ctx, `
		INSERT INTO sync_runs (workspace_id, source_id, connector, trigger, status, checkpoint_before)
		VALUES ($1, $2, $3, $4, 'queued', $5)
		RETURNING `+runCols,
		workspaceID, sourceID, connector, trigger, checkpointBefore,
	)
	return scanRun(row)
}

// SetSyncRunJobIDTx attaches the River job ID to a queued run inside a transaction.
func (s *Store) SetSyncRunJobIDTx(ctx context.Context, tx pgx.Tx, runID string, jobID int64) error {
	_, err := tx.Exec(ctx, `UPDATE sync_runs SET river_job_id = $2 WHERE id = $1`, runID, jobID)
	return MapError(err)
}

// MarkSyncRunRunning transitions a run to running state.
func (s *Store) MarkSyncRunRunning(ctx context.Context, runID string) (SyncRun, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE sync_runs
		SET status = 'running', started_at = COALESCE(started_at, now())
		WHERE id = $1
		RETURNING `+runCols,
		runID,
	)
	return scanRun(row)
}

// CompleteSyncRun marks a run succeeded and stores summary metrics.
func (s *Store) CompleteSyncRun(ctx context.Context, runID string, recordsUpserted int64, pagesFetched int, checkpointAfter json.RawMessage) (SyncRun, error) {
	if len(checkpointAfter) == 0 {
		checkpointAfter = json.RawMessage(`{}`)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE sync_runs
		SET status = 'succeeded',
		    records_upserted = $2,
		    pages_fetched = $3,
		    checkpoint_after = $4,
		    finished_at = now()
		WHERE id = $1
		RETURNING `+runCols,
		runID, recordsUpserted, pagesFetched, checkpointAfter,
	)
	return scanRun(row)
}

// FailSyncRun marks a run failed with a classified error kind and message.
func (s *Store) FailSyncRun(ctx context.Context, runID string, recordsUpserted int64, pagesFetched int, errKind, errMsg string) (SyncRun, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE sync_runs
		SET status = 'failed',
		    records_upserted = $2,
		    pages_fetched = $3,
		    error_kind = $4,
		    error_message = $5,
		    finished_at = now()
		WHERE id = $1
		RETURNING `+runCols,
		runID, recordsUpserted, pagesFetched, errKind, errMsg,
	)
	return scanRun(row)
}

// GetSyncRun returns a sync run scoped to a workspace.
func (s *Store) GetSyncRun(ctx context.Context, workspaceID, runID string) (SyncRun, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+runCols+`
		FROM sync_runs
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, runID)
	return scanRun(row)
}

// ListSyncRuns returns recent sync runs for a workspace, optionally filtered by source.
func (s *Store) ListSyncRuns(ctx context.Context, workspaceID, sourceID string, limit int) ([]SyncRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		rows pgx.Rows
		err  error
	)
	if sourceID != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT `+runCols+`
			FROM sync_runs
			WHERE workspace_id = $1 AND source_id = $2
			ORDER BY created_at DESC, id DESC
			LIMIT $3
		`, workspaceID, sourceID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT `+runCols+`
			FROM sync_runs
			WHERE workspace_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		`, workspaceID, limit)
	}
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	var out []SyncRun
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return out, nil
}
