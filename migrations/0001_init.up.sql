-- Aqueduct initial schema (PostgreSQL 16 compatible).

CREATE TABLE IF NOT EXISTS workspaces (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name           TEXT NOT NULL,
    slug           TEXT NOT NULL UNIQUE,
    api_key_prefix TEXT NOT NULL,
    api_key_hash   TEXT NOT NULL UNIQUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sources (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id       UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    connector          TEXT NOT NULL,
    credentials_ref    TEXT NOT NULL,
    webhook_secret_ref TEXT NOT NULL DEFAULT '',
    config             JSONB NOT NULL DEFAULT '{}'::jsonb,
    schedule_interval  INT NOT NULL DEFAULT 300 CHECK (schedule_interval >= 0),
    enabled            BOOLEAN NOT NULL DEFAULT true,
    checkpoint         JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_synced_at     TIMESTAMPTZ,
    next_sync_at       TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, name)
);

CREATE INDEX IF NOT EXISTS idx_sources_workspace_id
    ON sources (workspace_id);

CREATE INDEX IF NOT EXISTS idx_sources_due
    ON sources (next_sync_at)
    WHERE enabled = true AND schedule_interval > 0;

CREATE TABLE IF NOT EXISTS records (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id    UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    connector    TEXT NOT NULL,
    entity       TEXT NOT NULL,
    external_id  TEXT NOT NULL,
    origin       TEXT NOT NULL CHECK (origin IN ('sync', 'webhook')),
    payload      JSONB NOT NULL,
    occurred_at  TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    ingested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, source_id, entity, external_id)
);

CREATE INDEX IF NOT EXISTS idx_records_workspace_keyset
    ON records (workspace_id, updated_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_records_workspace_source_entity_keyset
    ON records (workspace_id, source_id, entity, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS sync_runs (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id         UUID NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    connector         TEXT NOT NULL,
    trigger           TEXT NOT NULL CHECK (trigger IN ('manual', 'schedule', 'retry')),
    status            TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
    records_upserted  BIGINT NOT NULL DEFAULT 0,
    pages_fetched     INT NOT NULL DEFAULT 0,
    checkpoint_before JSONB,
    checkpoint_after  JSONB,
    error_message     TEXT NOT NULL DEFAULT '',
    error_kind        TEXT NOT NULL DEFAULT '',
    river_job_id      BIGINT,
    started_at        TIMESTAMPTZ,
    finished_at       TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_sync_runs_workspace_created
    ON sync_runs (workspace_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_sync_runs_source_created
    ON sync_runs (source_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_sync_runs_status
    ON sync_runs (status)
    WHERE status IN ('queued', 'running');
