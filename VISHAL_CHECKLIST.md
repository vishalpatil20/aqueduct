# Vishal Checklist (Skipped / Manual Steps)

This checklist tracks everything that could not be executed in the build environment so you can finish or verify it directly on your machine.

## Why items are here

1. **Specification tail was truncated:** Your pasted spec ended mid-sentence under `Configuration` (`A source holds \`credentials_`), so the exact phase-by-phase proof commands, full API field names, and connector fixture specs were not included. Reasonable, production-grade defaults were implemented for all files listed in the Repository Layout.
2. **Linux host vs. Windows PowerShell:** This workspace runs Linux (`bash`), whereas the spec referenced Windows PowerShell (`winget`, `C:\tools\bin`, `SHELL := cmd.exe`). `Makefile` uses `ifeq ($(OS),Windows_NT) SHELL := cmd.exe endif` so it runs cleanly on both platforms.
3. **No Docker daemon access / missing local Postgres:** The user account does not have permission on `/var/run/docker.sock` (`sudo` was not used per spec rules), and `postgres`, `psql`, `migrate`, `kubectl`, and `k6` were not installed locally.

---

## 1. Local tools to install / configure (if running on Windows or completing on Linux)

- [ ] **Docker permissions (Linux):** Add your user to the `docker` group (`sudo usermod -aG docker $USER`) and restart your shell — or run on Windows with Docker Desktop `4.103.0`.
- [ ] **PostgreSQL client `16.16`** (`psql`) on `PATH`.
- [ ] **golang-migrate `v4.20.1`:** `go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1`.
- [ ] **kind `0.33.0`** (local machine has `0.26.0`).
- [ ] **kubectl `1.37.0`** (must be within one minor of `kindest/node:v1.37.0`).
- [ ] **k6 `2.4.0`**.
- [ ] **Go `1.27.5` globally** (note: `GOTOOLCHAIN=auto` already downloaded and compiled with `go1.27.5` automatically here).
- [ ] **Git `2.56.1` & GNU Make `4.4.1`** (local Linux host has `git 2.43.0` and `make 4.3`).
- [ ] Verify Helm: `v3.22.2` was installed to `~/.local/bin/helm` and already passed `helm lint`, `helm template`, and `helm package`.

## 2. Supply missing tail of specification (if you want exact contract alignment)

- [ ] Review implemented endpoints/schemas against the rest of your original spec:
  - `migrations/0001_init.up.sql` (`workspaces`, `sources`, `records`, `sync_runs`)
  - `internal/api/router.go` (route table & middleware order)
  - `internal/connector/{github,jira,slack}/` (mapping shape, checkpoint format, webhook headers)
  - `deploy/helm/aqueduct/values.yaml` & `templates/prometheusrule.yaml` (3 SLOs + burn-rate alerts)
- [ ] If any field/proof command in the truncated tail differs, paste the missing section and update.
- [ ] Check whether `github.com/knadh/koanf/parsers/yaml` (`v1.1.0`) is acceptable — it was added because `koanf/v2` requires a YAML parser module to load `AQUEDUCT_CONFIG_FILE`.

## 3. Pin Distroless base image digest (`Dockerfile`)

- [ ] Run:
  ```bash
  docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot
  ```
- [ ] Replace `FROM gcr.io/distroless/static-debian12:nonroot` in `Dockerfile` with `FROM gcr.io/distroless/static-debian12@sha256:<digest>` and commit.

## 4. Run the Docker Compose stack, migrations, seed & smoke test

- [ ] Build the container image: `make docker-build`
- [ ] Start Postgres `16.16` (port `5433`), `migrate`, `app` (`:8080` / `:9090`), Prometheus `v3.17.0` (`:9091`), and Grafana `13.4.1` (`:3000`):
  ```bash
  make compose-up
  ```
- [ ] Seed the dev workspace & disabled GitHub source:
  ```bash
  AQUEDUCT_DATABASE_URL="postgres://aqueduct:aqueduct_dev_password@localhost:5433/aqueduct?sslmode=disable" make seed
  ```
- [ ] Verify `/healthz`, `/readyz`, `/status`, and Prometheus `/metrics` on `:9090/metrics`.
- [ ] Test bootstrap workspace creation (`POST /v1/workspaces` with `Authorization: Bearer dev-bootstrap-token`), source CRUD, manual sync, and signed webhook delivery.
- [ ] Test `migrations/0001_init.down.sql` reversibility against a throwaway local Postgres database (dev only).
- [ ] Save a real screenshot of the Grafana Overview dashboard to `docs/images/overview.png` and link it from `README.md`.

## 5. Run the killed-connector failure drill

- [ ] Follow the procedure in `docs/failure-drills.md` (`docker kill aqueduct-app` mid-sync, verify checkpoint saved after page 1, restart container, verify River resumes and produces zero duplicate records).
- [ ] Record the actual commands, timestamps, checkpoint values, and row counts in `docs/failure-drills.md`.

## 6. Run k6 load tests and record real numbers

- [ ] Against the running stack:
  ```bash
  AQUEDUCT_URL=http://localhost:8080 AQUEDUCT_API_KEY=<key> k6 run loadtest/records.js
  AQUEDUCT_URL=http://localhost:8080 AQUEDUCT_SOURCE_ID=<id> AQUEDUCT_WEBHOOK_SECRET=<secret> k6 run loadtest/webhook.js
  ```
- [ ] Paste the raw k6 summaries and machine specs into `docs/loadtest-results.md`.

## 7. Run the kind + Helm + kube-prometheus-stack demo

- [ ] Create cluster: `make kind-create` (uses `kindest/node:v1.37.0`)
- [ ] Load image into kind: `kind load docker-image aqueduct:dev --name aqueduct`
- [ ] Deploy Postgres: `kubectl apply -f deploy/kind/postgres.yaml`
- [ ] Install `kube-prometheus-stack` chart `96.11.0`:
  ```bash
  helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
  helm install kube-prometheus-stack prometheus-community/kube-prometheus-stack --version 96.11.0 -n monitoring --create-namespace
  ```
- [ ] Install Aqueduct chart with kind overrides:
  ```bash
  helm upgrade --install aqueduct deploy/helm/aqueduct -f deploy/helm/aqueduct/values-kind.yaml -n aqueduct --create-namespace
  ```
- [ ] Verify the pre-install migration Job completes, `ServiceMonitor`, `PrometheusRule`, and dashboard `ConfigMap` are picked up.

## 8. Terraform GCP deployment (optional / when GCP account is ready)

- [ ] Configure remote backend if desired and copy `deploy/terraform/envs/demo/terraform.tfvars.example` to `terraform.tfvars` (gitignored).
- [ ] Verify `.terraform.lock.hcl` is committed (generated during `terraform init -backend=false`).
- [ ] Run `terraform -chdir=deploy/terraform/envs/demo plan` and `apply` only when you intend to provision billable GCP resources (VPC, NAT, GKE, Cloud SQL Postgres 16, Secret Manager).

## 9. Remote repository & CI/CD

- [ ] Repository is local-only per spec instructions. When ready:
  ```bash
  gh repo create aqueduct --private --source . --push
  ```
- [ ] Push tags (`git push --tags`) only if you want `release.yml` to build/push `ghcr.io` image and package the chart for `v*` tags.
- [ ] Note: Verify `actions/checkout@v7`, `actions/setup-go@v7`, and `docker/build-push-action@v7` resolve on GitHub Actions when you first push.

## 10. Optional: Phase-by-phase proof log audit

- [ ] Review `docs/phase-log.md` — entries reflect the real commands run in this Linux environment. Re-run any proof commands from your original spec once you have the full stack running and append them.
