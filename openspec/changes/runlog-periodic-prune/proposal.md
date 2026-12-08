## Why

Runlog pruning currently runs only once at daemon startup. A long-lived daemon
keeps terminal runs and their events beyond the configured retention window until
the next restart, so the database can grow without bound during normal operation
(AUR-036).

## What Changes

- Keep the startup prune and add a daily prune ticker tied to the daemon context.
- Reuse the existing `observability.retention_days` setting; explicit 0 still
  disables automatic pruning.
- Preserve running runs and runs inside the retention window.
- Document the periodic behavior in the operations guide.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `runtime-operations`: add a requirement that runlog retention is enforced
  periodically, not only at startup.

## Impact

`cmd/aurelia/app.go`, app/runlog tests, `docs/OPERATIONS.md`.
