package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Record represents a canonical normalized record stored in Postgres.
type Record struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspace_id"`
	SourceID    string          `json:"source_id"`
	Connector   string          `json:"connector"`
	Entity      string          `json:"entity"`
	ExternalID  string          `json:"external_id"`
	Origin      string          `json:"origin"`
	Payload     json.RawMessage `json:"payload"`
	OccurredAt  *time.Time      `json:"occurred_at,omitempty"`
	UpdatedAt   time.Time       `json:"updated_at"`
	IngestedAt  time.Time       `json:"ingested_at"`
}

// UpsertRecordInput holds fields for idempotently inserting or updating a record.
type UpsertRecordInput struct {
	WorkspaceID string
	SourceID    string
	Connector   string
	Entity      string
	ExternalID  string
	Origin      string
	Payload     json.RawMessage
	OccurredAt  *time.Time
}

// ListRecordsParams specifies filters and keyset cursor bounds for listing records.
type ListRecordsParams struct {
	WorkspaceID     string
	SourceID        string
	Entity          string
	Connector       string
	CursorUpdatedAt *time.Time
	CursorID        string
	Limit           int
}

const recordCols = `id, workspace_id, source_id, connector, entity, external_id, origin, payload, occurred_at, updated_at, ingested_at`

func scanRecord(row pgx.Row) (Record, error) {
	var r Record
	err := row.Scan(
		&r.ID, &r.WorkspaceID, &r.SourceID, &r.Connector,
		&r.Entity, &r.ExternalID, &r.Origin, &r.Payload,
		&r.OccurredAt, &r.UpdatedAt, &r.IngestedAt,
	)
	if err != nil {
		return Record{}, MapError(err)
	}
	return r, nil
}

// UpsertRecord inserts or updates a single canonical record idempotently.
func (s *Store) UpsertRecord(ctx context.Context, in UpsertRecordInput) (Record, error) {
	payload := in.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO records (workspace_id, source_id, connector, entity, external_id, origin, payload, occurred_at, updated_at, ingested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now(), now())
		ON CONFLICT (workspace_id, source_id, entity, external_id) DO UPDATE SET
			connector = EXCLUDED.connector,
			origin = EXCLUDED.origin,
			payload = EXCLUDED.payload,
			occurred_at = COALESCE(EXCLUDED.occurred_at, records.occurred_at),
			updated_at = now()
		RETURNING `+recordCols,
		in.WorkspaceID, in.SourceID, in.Connector, in.Entity, in.ExternalID, in.Origin, payload, in.OccurredAt,
	)
	return scanRecord(row)
}

// UpsertRecordsBatch upserts a batch of records inside a single transaction.
func (s *Store) UpsertRecordsBatch(ctx context.Context, inputs []UpsertRecordInput) (int64, error) {
	if len(inputs) == 0 {
		return 0, nil
	}
	var count int64
	err := s.WithTx(ctx, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for _, in := range inputs {
			payload := in.Payload
			if len(payload) == 0 {
				payload = json.RawMessage(`{}`)
			}
			batch.Queue(`
				INSERT INTO records (workspace_id, source_id, connector, entity, external_id, origin, payload, occurred_at, updated_at, ingested_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now(), now())
				ON CONFLICT (workspace_id, source_id, entity, external_id) DO UPDATE SET
					connector = EXCLUDED.connector,
					origin = EXCLUDED.origin,
					payload = EXCLUDED.payload,
					occurred_at = COALESCE(EXCLUDED.occurred_at, records.occurred_at),
					updated_at = now()
			`, in.WorkspaceID, in.SourceID, in.Connector, in.Entity, in.ExternalID, in.Origin, payload, in.OccurredAt)
		}
		br := tx.SendBatch(ctx, batch)
		defer br.Close()

		for range inputs {
			tag, err := br.Exec()
			if err != nil {
				return MapError(err)
			}
			count += tag.RowsAffected()
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

// GetRecord retrieves a single record scoped to a workspace.
func (s *Store) GetRecord(ctx context.Context, workspaceID, recordID string) (Record, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+recordCols+`
		FROM records
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, recordID)
	return scanRecord(row)
}

// ListRecords returns records ordered by (updated_at DESC, id DESC) using keyset pagination.
// It fetches limit+1 rows so callers can determine whether a next page exists.
func (s *Store) ListRecords(ctx context.Context, p ListRecordsParams) ([]Record, bool, error) {
	limit := p.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	clauses := []string{"workspace_id = $1"}
	args := []any{p.WorkspaceID}
	argIdx := 2

	if p.SourceID != "" {
		clauses = append(clauses, fmt.Sprintf("source_id = $%d", argIdx))
		args = append(args, p.SourceID)
		argIdx++
	}
	if p.Entity != "" {
		clauses = append(clauses, fmt.Sprintf("entity = $%d", argIdx))
		args = append(args, p.Entity)
		argIdx++
	}
	if p.Connector != "" {
		clauses = append(clauses, fmt.Sprintf("connector = $%d", argIdx))
		args = append(args, p.Connector)
		argIdx++
	}
	if p.CursorUpdatedAt != nil && p.CursorID != "" {
		clauses = append(clauses, fmt.Sprintf("(updated_at, id) < ($%d, $%d)", argIdx, argIdx+1))
		args = append(args, *p.CursorUpdatedAt, p.CursorID)
		argIdx += 2
	}

	args = append(args, limit+1)
	query := fmt.Sprintf(`
		SELECT %s
		FROM records
		WHERE %s
		ORDER BY updated_at DESC, id DESC
		LIMIT $%d
	`, recordCols, strings.Join(clauses, " AND "), argIdx)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, MapError(err)
	}
	defer rows.Close()

	out := make([]Record, 0, limit+1)
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, MapError(err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}
