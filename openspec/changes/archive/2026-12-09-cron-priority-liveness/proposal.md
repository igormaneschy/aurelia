## Why

Two remaining review items affect dispatch fairness and cron liveness:
continuous interactive traffic can starve cron/background dispatch because
`canAcquire` requires zero active interactive work (AUR-026), and cron
`ExecuteSync` has no liveness preflight or retry contract (AUR-027).

## What Changes

- Reserve one lower-priority dispatch slot: one cron or background request may
  proceed while interactive work is active, but a second lower-priority request
  waits. Background still yields to cron.
- Add a cron liveness preflight: `Ping` with a bounded timeout before preparing,
  approving, or executing a job. A failed ping skips the run and does not consume
  the approval.
- Decide the retry contract: no automatic retry after dispatch. Failures are
  recorded; recurring jobs retry on their next schedule, one-shot jobs require a
  new approval.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `pi-sdk-bridge`: lower-priority dispatch gets a reserved slot.
- `cron-runtime-resilience`: cron liveness preflight and explicit no-retry
  contract after dispatch.

## Impact

`internal/bridge/priority.go`, bridge priority tests, `internal/cron/runtime.go`,
cron runtime tests, and cron/operations documentation.
