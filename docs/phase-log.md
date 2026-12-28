# Aqueduct Phase Log

> Note: Built on Linux (`bash`) with `go1.27.5` (auto-fetched via `GOTOOLCHAIN=auto`), `helm v3.22.2`, and `terraform v1.17.3`.

## Phase 0 — Foundation, Config, Telemetry & ADRs
- Date: 2026-12-27
- Command: `GOTOOLCHAIN=auto go version && GOTOOLCHAIN=auto go mod tidy`
- Output:
  - `go version go1.27.5 linux/amd64`
  - All pinned modules resolved with exit code `0` (`chi v5.5.0`, `river v0.51.3`, `pgx v5.11.0`, `golang-migrate v4.20.1`, `koanf v2.4.1`, `otel v1.48.0`, `exporters/prometheus v0.70.0`, `prometheus/client_golang v1.25.0`, `testify v1.12.1`, plus `koanf/parsers/yaml v1.1.0` for YAML config file support).
- Command: `./bin/aqueduct 2>&1; echo "exit=$?"`
- Output:
  - `{"time":"2026-12-27T13:43:59.467573578+05:30","level":"ERROR","msg":"invalid configuration","error":"AQUEDUCT_DATABASE_URL is required"}`
  - `exit=1`

## Phase 1 — Migrations, Store, Migrate & Seed Commands
- Date: 2026-12-27
- Command: `make build-migrate build-seed`
- Output: built `bin/migrate` and `bin/seed` with exit code `0`.
- Pending: applying migrations/seed against live `postgres:16.16`.

## Phase 2 — Connector Framework, GitHub Connector & Sync Service
- Date: 2026-12-27
- Command: `go test -race -v ./internal/connector/github`
- Output: `TestGitHubListAndPagination` PASS, `TestGitHubVerifyWebhook` (4 subtests) PASS.

## Phase 3 — HTTP API & Main Binary
- Date: 2026-12-27
- Command: `go vet ./... && go test -race -v ./internal/config ./internal/api && make build`
- Output:
  - `TestLoadValidationAndPrecedence` PASS
  - `TestHealthStatusAndAuthGuards` PASS
  - `TestCursorRoundTripAndAPIKeyVerification` PASS
  - Built `bin/aqueduct` cleanly with ldflags.

## Phase 4 — Observability & Dashboards
- Date: 2026-12-27
- Created `deploy/compose/prometheus.yml`, `deploy/compose/grafana/provisioning/`, `deploy/helm/aqueduct/files/dashboards/{overview,connectors,slo}.json`, and `deploy/helm/aqueduct/templates/prometheusrule.yaml` with 3 SLO burn-rate alerts.
- Pending: live compose Prometheus/Grafana scrape and `docs/images/overview.png` screenshot.

## Phase 5 — Helm Chart, kind & Terraform
- Date: 2026-12-27
- Command: `helm lint deploy/helm/aqueduct && helm template aqueduct deploy/helm/aqueduct -f deploy/helm/aqueduct/values-kind.yaml > /dev/null && helm package deploy/helm/aqueduct -d dist && terraform fmt -check -recursive deploy/terraform`
- Output:
  - `1 chart(s) linted, 0 chart(s) failed`
  - `Successfully packaged chart and saved it to: dist/aqueduct-0.1.0.tgz`
  - `terraform fmt -check` exited `0`
- Command: `terraform -chdir=deploy/terraform/envs/demo init -backend=false && terraform -chdir=deploy/terraform/envs/demo validate`
- Output:
  - Installed `hashicorp/google v6.50.0` and `hashicorp/random v3.9.1`, created `.terraform.lock.hcl`
  - `Success! The configuration is valid.`
- Pending: pinning distroless image digest in `Dockerfile`, `kind create cluster`, `helm install`, and `terraform plan`/`apply`.

## Phase 6 — Jira & Slack Connectors
- Date: 2026-12-27
- Command: `go test -race -v ./internal/connector/jira ./internal/connector/slack`
- Output:
  - `TestJiraListPaginationAndWebhook` PASS
  - `TestSlackListAndWebhook` PASS

## Phase 7 — Load Tests, CI/CD & Docs
- Date: 2026-12-27
- Created `loadtest/{records.js,webhook.js,README.md}`, `.github/workflows/{ci.yml,release.yml}`, `docs/{architecture.md,runbook.md,failure-drills.md,loadtest-results.md}`, and `README.md`.
- Pending: live k6 run and killed-connector drill execution.

## Live Stack Verification (Steps 2–4)
- Date: 2026-12-28
- **Compose up & health:** `AQUEDUCT_PG_PORT=5435 docker compose up -d` (`postgres:16.16` healthy, `migrate` applied schema + River migrations and exited `0`, `app` healthy, Prometheus target `up`, Grafana `13.4.1` `database: ok`).
- **Seed & probes:** `./bin/seed` seeded workspace `dev` and disabled source `github-demo`; `GET /healthz` → `200 {"status":"ok","version":"dev"}`, `GET /readyz` → `200 {"status":"ready","version":"dev"}`.
- **E2E sync:** Created workspace `acme`, added GitHub source `acme-issues`, triggered manual sync (`river_job_id=3`), verified `4` normalized records across `2` pages and checkpoint `{"issues": {"since": "2026-12-24T16:00:00Z"}}` in Postgres.
- **Failure drill:** Recorded in [failure-drills.md](failure-drills.md) (`SIGKILL` mid-sync, checkpoint survived, zero duplicates).
- **k6 load tests:** Recorded in [loadtest-results.md](loadtest-results.md) (`records.js`: 13,318 reqs, `0.00%` failed, `p(95)=2.69ms`; `webhook.js`: 4,383 reqs, `0.00%` failed, `p(95)=5ms`).

## Kubernetes Deployment Verification (`kind` v0.33.0 + Helm v3.22.2)
- Date: 2026-12-28
- Cluster: `kind create cluster --name aqueduct --config deploy/kind/kind-config.yaml` (`kindest/node:v1.37.0`)
- Bug caught & fixed during real install: `deploy/helm/aqueduct/templates/migrate-job.yaml` (`pre-install` hook) previously referenced chart-managed `ServiceAccount`/`ConfigMap`/`Secret` created after `pre-install` hooks; updated to run self-contained during `pre-install`/`pre-upgrade` and retain completed job visibility (`before-hook-creation`).
- Helm install: `helm upgrade --install aqueduct deploy/helm/aqueduct -f deploy/helm/aqueduct/values-kind.yaml -n aqueduct --set monitoring.serviceMonitor.enabled=false --set monitoring.prometheusRule.enabled=false --wait`
- Output:
```text
NAME                            READY   STATUS      RESTARTS   AGE
pod/aqueduct-77b665b8bd-vzxqz   1/1     Running     0          18s
pod/aqueduct-migrate-5pdqb      0/1     Completed   0          21s
pod/postgres-0                  1/1     Running     0          4m18s

NAME                         STATUS     COMPLETIONS   DURATION   AGE
job.batch/aqueduct-migrate   Complete   1/1           3s         21s

NAME               TYPE        CLUSTER-IP      EXTERNAL-IP   PORT(S)             AGE
service/aqueduct   ClusterIP   10.96.128.220   <none>        8080/TCP,9090/TCP   18s
service/postgres   ClusterIP   10.96.105.136   <none>        5432/TCP            4m18s
```
- Migration job logs: `schema migrations applied`, `river migrations applied`.
- Port-forward probes (`svc/aqueduct:8080`): `/healthz` → `{"status":"ok","version":"dev"}`, `/readyz` → `{"status":"ready","version":"dev"}`.
