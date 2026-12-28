# Aqueduct

Self-hostable, multi-tenant data sync and API platform written in Go. Aqueduct pulls records from third-party SaaS APIs (GitHub, Jira, Slack), normalizes them into a canonical PostgreSQL 16 schema, and exposes them via a keyset-paginated REST API and HMAC-verified inbound webhooks.

![Aqueduct Grafana Overview Dashboard](docs/images/overview.png)

## Benchmarks

Measured with `k6 v2.4.0` against the full `docker compose` stack (`aqueduct-app` distroless container + `postgres:16.16`) on a **personal laptop** (`HP Laptop 15s-fr2xxx`, `i3-1115G4`, `4` logical CPUs, `15Gi` RAM, native **Ubuntu 24.04.4 LTS** — not a cloud server, not WSL):

| Workload | Requests | Throughput | Error Rate | p95 Latency | Threshold |
| :--- | ---: | ---: | ---: | ---: | :--- |
| Read path (`GET /v1/records?limit=50`, 50 VUs) | 13,318 | **110.8 req/s** | 0.00% | **2.69ms** | `<250ms` |
| Write path (signed GitHub webhooks, 25 VUs) | 4,383 | **54.8 req/s** | 0.00% | **5ms** | `<300ms` |

Full output and hardware notes: [docs/loadtest-results.md](docs/loadtest-results.md).

## Key Properties

- **Single stateful dependency:** PostgreSQL 16 holds both canonical data and the [River](https://riverqueue.com) job queue, so creating a `sync_runs` row and enqueueing its job happen in one transaction.
- **Zero credentials in Postgres:** Sources store a `credentials_ref` environment variable name (and optional `webhook_secret_ref`).
- **Idempotent canonical records:** Upserts conflict on `(workspace_id, source_id, entity, external_id)` inside `records.payload JSONB`.
- **Operable out of the box:** OpenTelemetry Prometheus exporter, Grafana dashboards (`overview`, `connectors`, `slo`), three SLOs with burn-rate alerts, Helm 3 chart, kind config, and GKE Terraform modules.
- **Pinned distroless image:** Runtime base is pinned by OCI `sha256` digest in [Dockerfile](Dockerfile).

## Quick Start

```bash
# Run unit tests (race detector) and build binaries
make vet
make race
make build build-migrate build-seed

# Run store & sync Postgres integration tests (-p 1 avoids parallel MigrateRiver runs on one DB)
AQUEDUCT_TEST_DATABASE_URL="postgres://aqueduct:aqueduct_dev_password@127.0.0.1:5435/aqueduct_test?sslmode=disable" \
  go test -p 1 -race -cover ./internal/store ./internal/sync

# Start Postgres 16.16 (port 5433 by default), migrate, app (:8080 / :9090), Prometheus (:9091), Grafana (:3000)
make compose-up
```

## Documentation

- [Architecture](docs/architecture.md)
- [Operator Runbook](docs/runbook.md)
- [Failure Drills](docs/failure-drills.md)
- [Load Tests](loadtest/README.md) & [Results](docs/loadtest-results.md)
- [Phase Log](docs/phase-log.md)
- [ADRs](docs/adr/0001-pinned-stack.md)
