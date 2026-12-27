# ADR 0003: Credentials by Environment Reference

Status: Accepted

## Context

Third-party SaaS connectors require API tokens and webhook signing secrets. Storing raw secrets in Postgres increases blast radius on backups, read replicas, and SQL logs.

## Decision

Never store credentials in the database. Each source row stores a `credentials_ref` string (the name of an environment variable, e.g., `GITHUB_TOKEN_ACME`) and an optional `webhook_secret_ref`. At runtime, the process resolves the credential directly from the environment (populated by Kubernetes Secrets / GCP Secret Manager in production, or `.env` locally).

## Consequences

- Database dumps and read-only queries never expose upstream SaaS credentials.
- Rotating a credential means updating the secret manager / environment and restarting or reloading the pod — no schema migration or row update required.
- If a referenced environment variable is missing at sync time, the connector returns a non-retryable auth configuration error.
