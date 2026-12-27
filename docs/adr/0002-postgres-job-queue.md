# ADR 0002: Postgres-Backed Job Queue (River)

Status: Accepted

## Context

Sync jobs and periodic schedules need durable execution that survives process crashes without losing work or double-dispatching jobs.

## Decision

Use River (`github.com/riverqueue/river` v0.51.3) with the `riverpgxv5` driver on the same PostgreSQL 16 database used for application state, instead of introducing Redis or another broker.

## Consequences

- Exactly one stateful dependency (`postgres`) to operate, back up, and monitor.
- Jobs can be enqueued inside the same database transaction as the `sync_runs` row or source state change, eliminating split-brain failure modes.
- Queue depth is measured directly from the `river_job` table via an OpenTelemetry observable gauge.
