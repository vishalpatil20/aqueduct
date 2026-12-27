# Aqueduct Architecture

Aqueduct is a single-binary multi-tenant data sync and API platform backed by a single stateful dependency: PostgreSQL 16.

```mermaid
flowchart LR
  SaaS["SaaS APIs (GitHub, Jira, Slack)"] -->|Poll via Connector Framework| Worker["River Workers (sync.run)"]
  SaaS -->|Signed Webhooks| API["chi HTTP API (:8080)"]
  Client["Tenant Client (Bearer API Key)"] --> API
  API -->|Read/Write + Enqueue Tx| PG[("PostgreSQL 16 (Data + River Queue)")]
  Worker -->|Idempotent Upsert + Checkpoint| PG
  Prom["Prometheus (:9090)"] -->|Scrape /metrics| Metrics["OTel Exporter (:9090)"]
  Grafana["Grafana (:3000)"] --> Prom
```

## Request Path

1. Every request passes through `RequestID`, `RealIP`, `Recoverer`, `MetricsMiddleware`, and `Timeout(60s)`.
2. `/healthz`, `/readyz`, and `/status` are unauthenticated operational endpoints.
3. `POST /v1/workspaces` requires `AQUEDUCT_BOOTSTRAP_ENABLED=true` and a matching `AQUEDUCT_BOOTSTRAP_TOKEN`.
4. `POST /v1/webhooks/{connector}/{sourceID}` verifies the connector-specific HMAC-SHA256 signature using the secret stored in the env var named by `sources.webhook_secret_ref`.
5. All remaining `/v1/*` routes authenticate via `Authorization: Bearer <workspace_api_key>`, hashed with SHA-256 and compared in constant time.

## Sync Path

1. A manual trigger (`POST /v1/sources/{sourceID}/sync`) or the 30-second periodic River scheduler (`sync.schedule_tick`) opens a Postgres transaction, selects due sources with `FOR UPDATE SKIP LOCKED`, inserts a `sync_runs` row in `queued` state, and inserts a `sync.run` job into `river_job` in the same transaction.
2. River workers execute `internal/sync.Service.ExecuteRun`, instantiating the connector from `internal/connector.Registry`.
3. `internal/connector/framework.Runner` loops over entities, respects per-source rate limits, retries transient/rate-limit errors with exponential backoff and full jitter, batch-upserts canonical records, and persists the updated checkpoint after every page.

## Data Model

- `workspaces`: tenant identity, API key prefix, and unique SHA-256 key hash.
- `sources`: connector name, `credentials_ref`, `webhook_secret_ref`, JSONB config, schedule interval, enabled flag, JSONB checkpoint.
- `records`: canonical envelope columns plus `payload JSONB`, unique on `(workspace_id, source_id, entity, external_id)` for idempotent upserts, indexed on `(workspace_id, updated_at DESC, id DESC)` for keyset pagination.
- `sync_runs`: full execution lifecycle, counters, before/after checkpoints, error classification, and River job ID.
