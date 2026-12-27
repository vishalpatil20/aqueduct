# ADR 0004: Single API Key Auth per Workspace

Status: Accepted

## Context

Aqueduct is multi-tenant by workspace. The API needs lightweight, self-hostable tenant authentication without building a custom identity provider or SSO system (explicitly out of scope).

## Decision

Each workspace has an API key generated with CSPRNG entropy. Only the SHA-256 hex hash and a short display prefix are stored in `workspaces`. Requests authenticate via `Authorization: Bearer <api_key>`, hashed and compared in constant time. Workspace creation during initial bootstrap is optionally gated by `AQUEDUCT_BOOTSTRAP_ENABLED` and `AQUEDUCT_BOOTSTRAP_TOKEN`.

## Consequences

- Zero external auth dependencies.
- Compromised database rows cannot be replayed directly as bearer tokens.
- Multiple keys per workspace, scopes, and OIDC/SSO remain intentionally out of scope.
