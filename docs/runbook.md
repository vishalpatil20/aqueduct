# Operator Runbook

Four common operational scenarios for running Aqueduct in production or kind.

## 1. Rotate a Connector Credential

Credentials are never stored in Postgres (`docs/adr/0003-credentials-by-env-reference.md`).

1. Update the secret value in GCP Secret Manager (or Kubernetes `Secret`) referenced by the source's `credentials_ref`.
2. Restart the Deployment so pods reload the updated environment variable:
   `kubectl rollout restart deployment/aqueduct -n aqueduct`
3. Verify the next sync succeeds via `GET /v1/runs?source_id=<id>`.

## 2. Backfill / Reset a Source Checkpoint

1. Disable the source: `POST /v1/sources/{sourceID}/disable`.
2. Reset its checkpoint in Postgres:
   `UPDATE sources SET checkpoint = '{}'::jsonb WHERE id = '<sourceID>';`
3. Re-enable or trigger a manual sync: `POST /v1/sources/{sourceID}/sync`.
4. Upserts are idempotent on `(workspace_id, source_id, entity, external_id)`, so no duplicate records are created.

## 3. Investigate `AqueductAPIAvailabilityBurnFast` or `AqueductAPILatencyBurnFast`

1. Check pod readiness and database connectivity: `kubectl get pods -n aqueduct` and probe `/readyz`.
2. Review structured JSON logs for `error` entries grouped by `route` and `X-Request-Id`.
3. Check Postgres pool saturation and slow queries on `records` (`idx_records_workspace_keyset`).
4. Scale replicas or tune `AQUEDUCT_DATABASE_MAX_CONNS` if DB connections are healthy and CPU is high.

## 4. Investigate `AqueductSyncFailureBurnFast`

1. Query recent failed runs: `SELECT connector, error_kind, error_message, count(*) FROM sync_runs WHERE status = 'failed' AND created_at > now() - interval '1 hour' GROUP BY 1,2,3;`.
2. `auth`: verify the referenced env var exists and has not expired (see Scenario 1).
3. `rate_limit`: inspect `aqueduct_connector_ratelimit_remaining` on the Connectors Grafana dashboard and widen `schedule_interval` if needed.
4. `transient`: River retries automatically with backoff up to 5 attempts; verify upstream SaaS status page.
