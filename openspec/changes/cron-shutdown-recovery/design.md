## Context

See `proposal.md` for motivation. The v0.57.0 scheduler persists an execution
only after the run returns; `Scheduler.Wait` drains a graceful shutdown but does
not survive a hard cgroup kill. `ListDueJobs` already returns only approved jobs,
and the runtime re-verifies approval at dispatch. The cron store is SQLite with a
single connection and WAL.

## Goals / Non-Goals

**Goals:**

- Leave a durable `running` execution marker before the agent is dispatched.
- Reconcile orphaned `running` rows to `interrupted` before the scheduler starts.
- Avoid re-running a dispatched `once` job; keep recurring schedules intact.
- Remove the provisional row when approval verification fails.
- Determine whether the systemd/ai-jail stop path can drain gracefully.

**Non-Goals:**

- Exactly-once execution of external side effects across crashes.
- Resuming the agent session or continuing a partially executed prompt.
- Changing approval semantics or adding new approval surfaces.
- Redesigning ai-jail or systemd sandboxing beyond a validated stop-path adjustment.

## Decisions

1. **Running row at dispatch.** Insert a `CronExecution` with `status=running`
   before calling `Runtime.ExecuteJob`, then update the same row by ID in the
   terminal transaction. Alternative: a separate in-flight table or runlog-only
   marker; rejected because `cron_executions` is the cron source of truth and an
   extra table would need its own reconciliation.

2. **Reconcile before the scheduler starts.** Run reconciliation synchronously at
   the top of `app.start` with a short timeout, before launching the scheduler
   goroutine. Alternative: a goroutine like `reconcileStaleRuns`; rejected because
   a due `once` job could be picked up before reconciliation deactivates it.

3. **Different job dispositions.** Reconcile a `once` job to inactive with no next
   run; keep recurring jobs active with their existing `next_run_at` and only set
   `last_status=interrupted`. Alternative: deactivate all reconciled jobs; rejected
   because it would silently stop recurring schedules.

4. **Delete on approval revocation.** If dispatch returns `ErrApprovalRequired`
   after the running row exists, delete the row. Alternative: mark it `skipped`;
   rejected because a row per approval race would pollute execution history.

5. **App-level durability first.** The running row plus boot reconciliation is the
   correctness mechanism because it works after SIGKILL. The systemd/ai-jail stop
   path is evaluated separately; if signal forwarding cannot be fixed without a
   fragile unit, record the limitation and keep the app-level guarantee.

## Risks / Trade-offs

- [Extra SQLite write per run] → one insert and one update per execution; WAL and
  the poll interval make this negligible.
- [Crash after the running insert but before the model call] → the run is recorded
  as interrupted and a `once` job is deactivated. This is conservative but the job
  was already approved and due; the user can create a new `once` job.
- [Two daemons sharing the database] → reconciliation assumes a single active
  daemon; the systemd unit already enforces one instance.
- [Final update fails] → the running row remains and the next boot reconciles it.
- [`systemctl restart` under ai-jail still kills the cgroup early] → the run is
  recorded as interrupted instead of the terminal success/failure; the agent may
  have performed side effects, which are not rolled back.

## Migration Plan

1. Deploy the binary; no schema migration is needed because `status` is already a
   free-form TEXT column.
2. On the first boot, reconciliation finds no `running` rows from older binaries.
3. Rollback: the previous binary ignores `running` rows; if a rollback happens
   mid-run, the row remains until the new binary reconciles it on a later boot.

## Open Questions

- Whether `KillMode=mixed` or an `ExecStop` signal to the daemon child lets the
  ai-jail unit drain without breaking sandboxing; resolved by the live experiment
  in task 4. If not safe, the app-level reconciliation remains the guarantee.
