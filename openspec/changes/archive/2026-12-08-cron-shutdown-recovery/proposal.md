## Why

During the v0.57.0 live validation, a `systemctl restart` during a cron run cut the
cgroup before the scheduler could persist the terminal execution. The `once` job
stayed active and ran again after boot, and the cancelled run left no record. The
`Scheduler.Wait` drain only covers graceful shutdown; state must survive a hard
process kill.

## What Changes

- Persist a `running` execution row before dispatching a cron job, then update the
  same row with the terminal result.
- Reconcile `running` rows from a previous process as `interrupted` at startup,
  before the scheduler starts.
- Deactivate reconciled `once` jobs so they do not run again; recurring jobs keep
  their next schedule and only record `last_status=interrupted`.
- Remove the provisional `running` row when approval verification fails after the
  row was created.
- Evaluate the systemd/ai-jail shutdown path; if validated, adjust the unit template
  so the daemon can drain before the cgroup is terminated.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cron-runtime-resilience`: add a requirement for recovery of in-flight cron runs
  after a daemon restart, including once/recurring behavior and start-persistence
  failure.

## Impact

`internal/cron/scheduler.go`, `internal/cron/store_executions.go`,
`internal/cron/types.go`, `cmd/aurelia/app.go`, scheduler/store tests,
`scripts/aurelia.service.tmpl` and the NAS operations documentation.
