# Failure Drills

## Killed-Connector Sync Recovery Drill

Status: **EXECUTED** (2026-12-28)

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

5. Restarted `./bin/aqueduct` (`2026-12-28T07:38:44Z`).
   - **Operational finding:** River's default `RescueStuckJobsAfter` is `1 hour`, so immediately after restart job `2` stayed in `state = running` rather than being rescued right away. A production follow-up is configuring a shorter `RescueStuckJobsAfter` / `JobTimeout` in `internal/store/queue.go` to bound recovery latency after hard kills.
6. Triggered a follow-up manual sync (`run_id = 974e28ee-9bb1-4a20-879b-ee2438567fbd`). It started from the persisted checkpoint `{"issues": {"since": "2026-12-22T12:00:00Z"}}`, fetched `3` records (`1002`, `1003`, `1004`), and completed with zero duplicates:

```text
                  id                  |  status   | records_upserted | pages_fetched |               checkpoint_before               |               checkpoint_after
--------------------------------------+-----------+------------------+---------------+-----------------------------------------------+-----------------------------------------------
 026a95ca-6e60-4d0c-9621-29ee05766923 | running   |                0 |             0 | {}                                            |
 974e28ee-9bb1-4a20-879b-ee2438567fbd | succeeded |                3 |             2 | {"issues": {"since": "2026-12-22T12:00:00Z"}} | {"issues": {"since": "2026-12-24T16:00:00Z"}}
(2 rows)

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
