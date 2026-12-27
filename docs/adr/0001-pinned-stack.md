# ADR 0001: Pinned Stack

Status: Accepted

## Context

Aqueduct pins every toolchain, runtime, library, container image, and chart version so local runs, CI, and deployments reproduce identically.

## Decision

Keep the versions pinned in the build specification (`Go 1.27.5`, `PostgreSQL 16.16`, `chi v5.5.0`, `River v0.51.3`, `pgx v5.11.0`, `golang-migrate v4.20.1`, `koanf v2.4.1`, `OpenTelemetry v1.48.0`, `prometheus/client_golang v1.25.0`, `testify v1.12.1`, `Helm 3.22.2`, `Prometheus 3.17.0`, `Grafana 13.4.1`, `kube-prometheus-stack 96.11.0`, `kind 0.33.0`, `kubectl 1.37.0`, `Terraform 1.17.3`, `k6 2.4.0`).

## Pinned choices I would change

- Helm 3.22.2 is specified; Helm 4.3.3 is current and installs the same chart, but Helm 3 is still what most operators have on their laptops.
- PostgreSQL 16.16 is specified; 18.7 is current, and a new deployment in 2026 would start there.
- The OpenTelemetry Prometheus exporter is scraped directly rather than going through a Collector; a Collector is the right answer once you have more than one service to instrument.
