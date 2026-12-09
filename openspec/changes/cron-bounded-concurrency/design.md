## Context

See `proposal.md`. `RunDueJobs` loops over `ListDueJobs` and calls
`runSingleJob` synchronously; `runSingleJob` already guards the same job with a
`sync.Map` and persists terminal state in a transaction. The batch collects
persistence errors and returns `processed` plus an aggregated error.

## Goals / Non-Goals

**Goals:**

- Allow two due jobs to overlap without changing the per-job lock or batch error
  semantics.
- Keep a hard bound of two concurrent jobs.
- Keep the default behavior safe for the single-bridge daemon.

**Non-Goals:**

- A dynamic worker pool, jitter, priority scheduling, or per-job concurrency
  limits.
- Changing the 30-minute job timeout or the batch limit of 50.
- Changing the bridge stream policy.

## Decisions

1. **Fixed default bound of two.** Add `Concurrency` to `SchedulerConfig`;
   `NewScheduler` defaults values <= 0 to two. Alternative: unbounded goroutines;
   rejected because a batch could spawn up to 50 agent runs.
2. **Semaphore + goroutines.** Acquire a slot before starting a job goroutine,
   collect results with a WaitGroup and a mutex, and wait for all goroutines
   before returning the batch result. Alternative: worker pool; rejected as
   premature for a fixed bound of two.
3. **Preserve the same-job lock.** `runSingleJob` keeps the `running` map
   check; concurrent duplicates are ignored.
4. **Keep batch aggregation.** Errors are appended with `job_id` and joined at
   the end, including `ctx.Err()` when the context ends.

## Risks / Trade-offs

- [Two agent runs consume more CPU/memory] → the bound is two and the job timeout
  is unchanged.
- [SQLite terminal writes contend] → the store has a single connection and a 5s
  busy timeout; terminal writes are short.
- [Different job order] → jobs start in list order, but completion order is not
  guaranteed; tests that need determinism set `Concurrency: 1`.
