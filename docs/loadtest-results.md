# Load Test Results

Status: **EXECUTED** (2026-12-28)

## Environment

- Machine: **Personal laptop** — `HP Laptop 15s-fr2xxx`, `11th Gen Intel(R) Core(TM) i3-1115G4 @ 3.00GHz` (`4` logical CPUs, `15Gi` RAM)
- OS: **Native `Ubuntu 24.04.4 LTS`** (`Linux 7.0.0-44-generic`) — **not a cloud server and not WSL**; both k6 and the Docker Compose stack ran on the same laptop
- Stack: `docker compose up -d` (`aqueduct-app` distroless container, `postgres:16.16`, `prom/prometheus:v3.17.0`, `grafana/grafana:13.4.1`)
- Aqueduct commit: `5b10eff` (`go1.27.5`)
- k6: `k6 v2.4.0 (commit/dd9395906d, go1.26.11, linux/amd64)`

## Read Path (`loadtest/records.js`)

Command: `AQUEDUCT_URL=http://127.0.0.1:8080 AQUEDUCT_API_KEY="$API_KEY" k6 run loadtest/records.js`

```text
  █ THRESHOLDS

    http_req_duration
    ✓ 'p(95)<250' p(95)=2.69ms

    http_req_failed
    ✓ 'rate<0.001' rate=0.00%


  █ TOTAL RESULTS

    checks_total.......: 26636   221.62913/s
    checks_succeeded...: 100.00% 26636 out of 26636
    checks_failed......: 0.00%   0 out of 26636

    ✓ status is 200
    ✓ has data array

    HTTP
    http_req_duration..............: avg=1.17ms   min=264.92µs med=907.99µs max=11.77ms  p(90)=2.03ms   p(95)=2.69ms
      { expected_response:true }...: avg=1.17ms   min=264.92µs med=907.99µs max=11.77ms  p(90)=2.03ms   p(95)=2.69ms
    http_req_failed................: 0.00%  0 out of 13318
    http_reqs......................: 13318  110.814565/s

    EXECUTION
    iteration_duration.............: avg=201.97ms min=200.41ms med=201.73ms max=217.65ms p(90)=203.08ms p(95)=203.89ms
    iterations.....................: 13318  110.814565/s
    vus............................: 1      min=1          max=49
    vus_max........................: 50     min=50         max=50

    NETWORK
    data_received..................: 39 MB  327 kB/s
    data_sent......................: 2.2 MB 18 kB/s

running (2m00.2s), 00/50 VUs, 13318 complete and 0 interrupted iterations
default ✓ [ 100% ] 00/50 VUs  2m0s
```

## Write Path (`loadtest/webhook.js`)

Command: `AQUEDUCT_URL=http://127.0.0.1:8080 AQUEDUCT_SOURCE_ID="$SRC_ID" AQUEDUCT_WEBHOOK_SECRET="whsec_loadtest" k6 run loadtest/webhook.js`

```text
  █ THRESHOLDS

    http_req_duration
    ✓ 'p(95)<300' p(95)=5ms

    http_req_failed
    ✓ 'rate<0.01' rate=0.00%


  █ TOTAL RESULTS

    checks_total.......: 4383    54.767654/s
    checks_succeeded...: 100.00% 4383 out of 4383
    checks_failed......: 0.00%   0 out of 4383

    ✓ status is 202

    HTTP
    http_req_duration..............: avg=2.63ms  min=1.07ms   med=2.21ms   max=22.55ms  p(90)=4.17ms  p(95)=5ms
      { expected_response:true }...: avg=2.63ms  min=1.07ms   med=2.21ms   max=22.55ms  p(90)=4.17ms  p(95)=5ms
    http_req_failed................: 0.00%  0 out of 4383
    http_reqs......................: 4383   54.767654/s

    EXECUTION
    iteration_duration.............: avg=203.5ms min=201.24ms med=203.04ms max=226.68ms p(90)=205.3ms p(95)=206.4ms
    iterations.....................: 4383   54.767654/s
    vus............................: 1      min=1         max=24
    vus_max........................: 25     min=25        max=25

    NETWORK
    data_received..................: 811 kB 10 kB/s
    data_sent......................: 2.8 MB 35 kB/s

running (1m20.0s), 00/25 VUs, 4383 complete and 0 interrupted iterations
default ✓ [ 100% ] 00/25 VUs  1m20s
```

Post-run Postgres verification: `origin = 'webhook'` held `4376` rows (random ID collisions in `webhook.js` were idempotently upserted without duplicates).
