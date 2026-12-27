# Failure Drills

## Killed-Connector Sync Recovery Drill

Status: **PENDING EXECUTION** (requires running Docker + Postgres stack; see `VISHAL_CHECKLIST.md`).

### Procedure

1. Start the compose stack (`make compose-up`), migrate, and seed.
2. Trigger a multi-page manual sync against a test source (or local mock server).
3. While page 1 is persisted and page 2 is in flight, kill the app container (`docker kill aqueduct-app`).
4. Verify `sources.checkpoint` in Postgres already reflects page 1.
5. Restart the app container (`docker start aqueduct-app`).
6. Confirm River re-claims the interrupted `sync.run` job, resumes from page 1's checkpoint, completes page 2, and produces zero duplicate rows in `records`.

### Recorded Result

_Pending live execution by Vishal — paste exact commands, timestamps, checkpoint values, and row counts here._
