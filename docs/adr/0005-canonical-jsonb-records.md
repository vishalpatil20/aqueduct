# ADR 0005: Canonical JSONB Records

Status: Accepted

## Context

Different SaaS connectors (GitHub, Jira, Slack) produce distinct schemas across entity types (`issues`, `pull_requests`, `messages`, etc.). Adding tables and migrations for every upstream field creates tight coupling between connector versions and core storage.

## Decision

Store all synced and webhook-ingested items in a single `records` table with strongly typed envelope columns (`id`, `workspace_id`, `source_id`, `connector`, `entity`, `external_id`, `origin`, `occurred_at`, `updated_at`, `ingested_at`) and a `payload JSONB` column holding the canonical normalized payload. Uniqueness is enforced on `(workspace_id, source_id, entity, external_id)` to support idempotent upserts.

## Consequences

- Re-running a sync or receiving duplicate webhooks is safe and updates the row in place without duplicating records.
- Keyset pagination uses `(updated_at, id)` backed by a composite B-tree index.
- Adding a new connector requires no database migration.
