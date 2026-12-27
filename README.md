# Aqueduct

Self-hostable, multi-tenant data sync and API platform written in Go. Aqueduct pulls records from third-party SaaS APIs (GitHub, Jira, Slack), normalizes them into a canonical PostgreSQL 16 schema, and exposes them via a keyset-paginated REST API and HMAC-verified inbound webhooks.

## Key Properties

- **Single stateful dependency:** PostgreSQL 16 holds both canonical data and the [River](https://riverqueue.com) job queue, so creating a `sync_runs` row and enqueueing its job happen in one transaction.
- **Zero credentials in Postgres:** Sources store a `credentials_ref` environment variable name (and optional `webhook_secret_ref`).
- **Idempotent canonical records:** Upserts conflict on `(workspace_id, source_id, entity, external_id)` inside `records.payload JSONB`.
- **Operable out of the box:** OpenTelemetry Prometheus exporter, Grafana dashboards (`overview`, `connectors`, `slo`), three SLOs with burn-rate alerts, Helm 3 chart, kind config, and GKE Terraform modules.

## Quick Start

```bash
# Run unit tests (race detector) and build binaries
make vet
make race
make build build-migrate build-seed

# Start Postgres 16.16 (port 5433), migrate, app (:8080 / :9090), Prometheus (:9091), Grafana (:3000)
make compose-up
```

See [VISHAL_CHECKLIST.md](VISHAL_CHECKLIST.md) for the exact steps that were skipped in the build environment (Docker/Postgres/kind/k6/Terraform apply/screenshots).

## Documentation

- [Architecture](docs/architecture.md)
- [Operator Runbook](docs/runbook.md)
- [Failure Drills](docs/failure-drills.md)
- [Load Tests](loadtest/README.md) & [Results](docs/loadtest-results.md)
- [Phase Log](docs/phase-log.md)
- [ADRs](docs/adr/0001-pinned-stack.md)
