# Load Tests

Two [k6](https://k6.io) scripts (pinned to `k6 2.4.0`) exercise the read and write paths against a running Aqueduct stack:

- `records.js`: Ramping virtual users against `GET /v1/records?limit=50`.
  - Thresholds: `<0.1%` failure rate, `p(95) < 250ms` (matches API availability and latency SLOs).
- `webhook.js`: Ramping virtual users sending HMAC-SHA256-signed GitHub `issues` webhooks to `POST /v1/webhooks/github/{sourceID}`.
  - Thresholds: `<1%` failure rate, `p(95) < 300ms`.

## Running

```bash
export AQUEDUCT_URL=http://localhost:8080
export AQUEDUCT_API_KEY=<workspace-api-key>
k6 run loadtest/records.js

export AQUEDUCT_SOURCE_ID=<github-source-uuid>
export AQUEDUCT_WEBHOOK_SECRET=<matching-env-secret>
k6 run loadtest/webhook.js
```

Record the machine specs and actual k6 output in `docs/loadtest-results.md`.
