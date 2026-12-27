package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Source represents a configured connector instance belonging to a workspace.
type Source struct {
	ID               string          `json:"id"`
	WorkspaceID      string          `json:"workspace_id"`
	Name             string          `json:"name"`
	Connector        string          `json:"connector"`
	CredentialsRef   string          `json:"credentials_ref"`
	WebhookSecretRef string          `json:"webhook_secret_ref,omitempty"`
	Config           json.RawMessage `json:"config"`
	ScheduleInterval int             `json:"schedule_interval"`
	Enabled          bool            `json:"enabled"`
	Checkpoint       json.RawMessage `json:"checkpoint"`
	LastSyncedAt     *time.Time      `json:"last_synced_at,omitempty"`
	NextSyncAt       *time.Time      `json:"next_sync_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// CreateSourceInput holds parameters for creating a source.
type CreateSourceInput struct {
	WorkspaceID      string
	Name             string
	Connector        string
	CredentialsRef   string
	WebhookSecretRef string
	Config           json.RawMessage
	ScheduleInterval int
	Enabled          bool
}

// UpdateSourceInput holds mutable fields for updating a source.
type UpdateSourceInput struct {
	Name             *string
	CredentialsRef   *string
	WebhookSecretRef *string
	Config           json.RawMessage
	ScheduleInterval *int
}

const sourceCols = `id, workspace_id, name, connector, credentials_ref, webhook_secret_ref, config, schedule_interval, enabled, checkpoint, last_synced_at, next_sync_at, created_at, updated_at`

func scanSource(row pgx.Row) (Source, error) {
	var src Source
	err := row.Scan(
		&src.ID, &src.WorkspaceID, &src.Name, &src.Connector,
		&src.CredentialsRef, &src.WebhookSecretRef, &src.Config,
		&src.ScheduleInterval, &src.Enabled, &src.Checkpoint,
		&src.LastSyncedAt, &src.NextSyncAt, &src.CreatedAt, &src.UpdatedAt,
	)
	if err != nil {
		return Source{}, MapError(err)
	}
	return src, nil
}

// CreateSource inserts a new source row.
func (s *Store) CreateSource(ctx context.Context, in CreateSourceInput) (Source, error) {
	cfg := in.Config
	if len(cfg) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	var nextSync *time.Time
	if in.Enabled && in.ScheduleInterval > 0 {
		t := time.Now().UTC().Add(time.Duration(in.ScheduleInterval) * time.Second)
		nextSync = &t
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO sources (workspace_id, name, connector, credentials_ref, webhook_secret_ref, config, schedule_interval, enabled, next_sync_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+sourceCols,
		in.WorkspaceID, in.Name, in.Connector, in.CredentialsRef, in.WebhookSecretRef, cfg, in.ScheduleInterval, in.Enabled, nextSync,
	)
	return scanSource(row)
}

// GetSource retrieves a source scoped to a workspace.
func (s *Store) GetSource(ctx context.Context, workspaceID, sourceID string) (Source, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+sourceCols+`
		FROM sources
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, sourceID)
	return scanSource(row)
}

// GetSourceByID retrieves a source by global ID (used by workers and webhook intake).
func (s *Store) GetSourceByID(ctx context.Context, sourceID string) (Source, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+sourceCols+`
		FROM sources
		WHERE id = $1
	`, sourceID)
	return scanSource(row)
}

// ListSources returns all sources for a workspace ordered by name.
func (s *Store) ListSources(ctx context.Context, workspaceID string) ([]Source, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+sourceCols+`
		FROM sources
		WHERE workspace_id = $1
		ORDER BY name ASC
	`, workspaceID)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	var out []Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return out, nil
}

// UpdateSource updates mutable configuration fields on a source.
func (s *Store) UpdateSource(ctx context.Context, workspaceID, sourceID string, in UpdateSourceInput) (Source, error) {
	var cfg json.RawMessage
	if len(in.Config) > 0 {
		cfg = in.Config
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE sources
		SET
			name = COALESCE($3, name),
			credentials_ref = COALESCE($4, credentials_ref),
			webhook_secret_ref = COALESCE($5, webhook_secret_ref),
			config = COALESCE($6, config),
			schedule_interval = COALESCE($7, schedule_interval),
			updated_at = now()
		WHERE workspace_id = $1 AND id = $2
		RETURNING `+sourceCols,
		workspaceID, sourceID, in.Name, in.CredentialsRef, in.WebhookSecretRef, cfg, in.ScheduleInterval,
	)
	return scanSource(row)
}

// SetSourceEnabled toggles whether a source participates in scheduled syncs.
func (s *Store) SetSourceEnabled(ctx context.Context, workspaceID, sourceID string, enabled bool) (Source, error) {
	var nextSync *time.Time
	if enabled {
		t := time.Now().UTC()
		nextSync = &t
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE sources
		SET
			enabled = $3,
			next_sync_at = CASE WHEN $3 AND schedule_interval > 0 THEN COALESCE(next_sync_at, $4) ELSE NULL END,
			updated_at = now()
		WHERE workspace_id = $1 AND id = $2
		RETURNING `+sourceCols,
		workspaceID, sourceID, enabled, nextSync,
	)
	return scanSource(row)
}

// DeleteSource deletes a source scoped to a workspace.
func (s *Store) DeleteSource(ctx context.Context, workspaceID, sourceID string) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM sources
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, sourceID)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SaveCheckpoint persists the connector checkpoint and advances last_synced_at.
func (s *Store) SaveCheckpoint(ctx context.Context, sourceID string, checkpoint json.RawMessage) error {
	if len(checkpoint) == 0 {
		checkpoint = json.RawMessage(`{}`)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE sources
		SET checkpoint = $2, last_synced_at = now(), updated_at = now()
		WHERE id = $1
	`, sourceID, checkpoint)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDueSources selects enabled sources whose next_sync_at is due and advances
// next_sync_at inside the provided transaction so concurrent schedulers do not
// double-enqueue.
func (s *Store) ListDueSources(ctx context.Context, tx pgx.Tx, limit int) ([]Source, error) {
	rows, err := tx.Query(ctx, `
		WITH due AS (
			SELECT id
			FROM sources
			WHERE enabled = true
			  AND schedule_interval > 0
			  AND (next_sync_at IS NULL OR next_sync_at <= now())
			ORDER BY next_sync_at ASC NULLS FIRST
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE sources s
		SET next_sync_at = now() + make_interval(secs => s.schedule_interval),
		    updated_at = now()
		FROM due
		WHERE s.id = due.id
		RETURNING s.id, s.workspace_id, s.name, s.connector, s.credentials_ref, s.webhook_secret_ref,
		          s.config, s.schedule_interval, s.enabled, s.checkpoint, s.last_synced_at,
		          s.next_sync_at, s.created_at, s.updated_at
	`, limit)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	var out []Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return out, nil
}
