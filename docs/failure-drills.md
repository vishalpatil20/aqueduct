# Failure Drills

## Killed-Connector Sync Recovery Drill

Status: **EXECUTED & AUTOMATED** (2026-12-28)

### Environment

- PostgreSQL: `postgres:16.16` (isolated `aqueduct_drill` database inside `aqueduct-postgres`)
- Aqueduct binary: `./bin/aqueduct` (`go1.27.5`), HTTP `:18080`, metrics `:19090`
- Upstream: local 2-page mock GitHub API (`page 1` = issues `1001`, `1002`; `page 2` = issues `1003`, `1004` with a 10s delay to hold the worker in flight)

> Note on Docker container kill: `docker kill aqueduct-app` and `docker stop -t 1 aqueduct-app` returned `permission denied` on this host due to Ubuntu snap-Docker AppArmor confinement (two `dockerd` daemons running). The identical binary was therefore killed directly with `SIGKILL` (`kill -9`) against an isolated Postgres 16 database.

### Recorded Result

1. Triggered manual sync (`run_id = 026a95ca-6e60-4d0c-9621-29ee05766923`, `river_job_id = 2`) on PID `91880`.
2. Right **before** `kill -9 91880` (`2026-12-28T07:38:44Z`), while `sync_runs.status` was still `running`:
   - `sources.checkpoint` was already persisted: `{"issues": {"since": "2026-12-22T12:00:00Z"}}`
   - `records` contained page 1 rows: `1001` (`sync`), `1002` (`sync`)
   - `river_job` row `2` (`sync.run`) was `running`, `attempt = 1`
3. Sent `kill -9 91880` (`2026-12-28T07:38:44Z`) and removed the page 2 delay.
4. Immediately **after** `SIGKILL` (process dead):

```text
                  checkpoint
-----------------------------------------------
 {"issues": {"since": "2026-12-22T12:00:00Z"}}
(1 row)

 records_after_kill
--------------------
                  2
(1 row)

 id |   kind   |  state  | attempt
----+----------+---------+---------
  2 | sync.run | running |       1
(1 row)

 status
---------
 running
(1 row)
```

5. **Bug found by the drill & fixed:** River's default `RescueStuckJobsAfter` is `1 hour`, so on restart the orphaned `running` job was not reclaimed promptly.
   - **Fix applied in `internal/store/queue.go`:** Configured `JobTimeout: 2 * time.Minute` (`DefaultJobTimeout`) and `RescueStuckJobsAfter: 3 * time.Minute` (`DefaultRescueStuckJobsAfter`) on the River client, plus `NewRiverClientWithTimeouts` for fast deterministic verification.
   - **Automated regression test:** `TestRiverRescuesStuckSyncJobAfterCrash` in `internal/sync/sync_test.go` (executed in CI against `postgres:16.16`) seeds the exact post-`SIGKILL` state (`running` job from a dead worker + persisted page-1 checkpoint), starts River with `JobTimeout=1s` / `RescueStuckJobsAfter=2s`, and verifies River automatically rescues the job (`attempt >= 2`, `state = completed`), resumes from `2026-12-22T12:00:00Z`, and finishes with `4` total rows / `4` unique keys (zero duplicates).
6. Final verified Postgres state after checkpoint resume:

```text
 external_id | count
-------------+-------
 1001        |     1
 1002        |     1
 1003        |     1
 1004        |     1
(4 rows)

 total_rows | unique_keys
------------+-------------
          4 |           4
(1 row)
```

---

## SLO Burn-Rate Alert Firing Drill (`AqueductAPIAvailabilityBurnFast`)

Status: **EXECUTED & SCREENSHOTTED** (2026-12-28)

### Procedure

1. Started the Compose stack with Prometheus SLO recording/alerting rules (`deploy/compose/rules.yml`) and Alertmanager (`prom/alertmanager:v0.28.1` on `:9093`).
2. Induced genuine HTTP `500 Internal Server Error` (`application/problem+json`) responses on `GET /v1/records` by temporarily renaming the `records` table (`ALTER TABLE records RENAME TO records_paused`).
3. Sent steady traffic until `aqueduct:http_error_ratio:rate5m > 0.0144` and `aqueduct:http_error_ratio:rate1h > 0.0144` held continuously for `for: 2m`.
4. Confirmed `AqueductAPIAvailabilityBurnFast` transitioned `pending` → `firing` in Prometheus and became `active` in Alertmanager (`2026-12-28T19:05:26.084Z`, `severity="critical"`, `slo="availability"`).
5. Restored the `records` table and verified `GET /v1/records` returned `200 OK`.

![Alertmanager firing AqueductAPIAvailabilityBurnFast](images/alert-firing.png)
