## Context

See `proposal.md`. `requestSlotTracker.canAcquire` blocks cron until no
interactive request is active and background until no cron is active, so a
continuous interactive stream can starve both. `BridgeCronRuntime.runJob` calls
`r.execute` (usually `Bridge.ExecuteSync`) exactly once after approval; there is
no preflight and no retry.

## Goals / Non-Goals

**Goals:**

- Let one cron/background request dispatch while interactive work is active.
- Keep the reserved slot bounded to one lower-priority request.
- Fail fast when the bridge cannot answer a liveness ping.
- Document and enforce the no-retry contract after dispatch.

**Non-Goals:**

- Priority aging with time thresholds or a dynamic scheduler.
- Retrying cron prompts after dispatch (side effects are not idempotent).
- Changing the 32 ordinary stream cap, the probe slot, or the 30-minute job
  timeout.

## Decisions

1. **Reserved lower-priority slot.** `canAcquire` allows cron when no other
   cron/background is active, even with interactive active. Background uses the
   same reserved slot only when no cron is active. Alternative: aging thresholds;
   rejected for now because a single reserved slot is simpler and bounded.
2. **Liveness ping before approval.** Add a `ping` function to
   `BridgeCronRuntime` (set from `Bridge.Ping`) and call it with a 30s timeout
   before `prepareJobRequest` and `verifyApproval`. A failure does not consume
   the approval claim. Alternative: ping after approval; rejected because a
   failed liveness check would waste the single-use dispatch claim.
3. **No retry after dispatch.** The runtime does not repeat `r.execute`. Cron
   prompts may have external side effects, and an approval claim is single-use.
   Recurring jobs retry at the next schedule; one-shot jobs need a new approval.
   Alternative: retry transient errors; rejected because duplicates cannot be
   ruled out.

## Risks / Trade-offs

- [One lower-priority request overlaps interactive] → the reserved slot is one
  and the bridge supports 32 streams; interactive still has priority for all
  other requests.
- [Liveness ping adds latency] → a running bridge answers quickly; the 30s
  timeout only bounds a cold or broken bridge.
- [No retry leaves a once job failed] → the failure is visible and the user can
  create/approve a new once job; recurring jobs retry on schedule.
