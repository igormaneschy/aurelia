## Context

See `proposal.md`. `pruneRunlogOnStartup` computes the cutoff from
`RunlogRetentionDays` and calls `runlog.Store.Prune` once. The daemon already
runs other periodic workers (session GC) against `a.cronCtx` and uses
`goSafe` for panic recovery.

## Goals / Non-Goals

**Goals:**

- Enforce the existing retention window while the daemon runs.
- Keep the startup prune and the explicit 0 = disabled behavior.
- Reuse the runlog store and logging conventions.

**Non-Goals:**

- Adding a new configuration key or a CLI prune command.
- Changing the retention semantics or deleting running runs.
- Sub-day pruning granularity.

## Decisions

1. **Daily ticker.** After the startup prune, a 24h ticker runs the same prune
   until `a.cronCtx` is cancelled. Alternative: an explicit operator command;
   rejected because a long-lived daemon should honor its configured retention
   without manual intervention.
2. **Single sequential worker.** The startup prune and the ticker run in the
   same goroutine, so they cannot overlap. Alternative: independent jobs;
   rejected because a prune can take up to 30s and concurrent runs add no value.
3. **Reuse the config.** No new key: `observability.retention_days` already
   defines the window, and 0 already means disabled.

## Risks / Trade-offs

- [A prune can take up to 30s] → it runs in its own goroutine with a bounded
  context and does not block the pipeline.
- [A run finishes during the prune] → the SQL excludes `running` rows, and the
  next daily prune catches it after the window.
- [Ticker drift] → a 24h interval is sufficient for a retention window measured
  in days.
