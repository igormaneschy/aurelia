## Why

The cron scheduler processes due jobs serially. A single job can occupy the run
for up to 30 minutes, blocking every other due job behind it (AUR-024). The review
asked for bounded concurrency, not an unbounded worker pool or jitter.

## What Changes

- Process up to two due jobs concurrently with a fixed small bound.
- Keep the per-job `running` lock so the same job cannot overlap itself.
- Keep the batch semantics: persistence failures are aggregated and do not abort
  the remaining jobs.
- Expose the concurrency knob in `SchedulerConfig` for tests, defaulting to two.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cron-runtime-resilience`: add a requirement for bounded concurrent job
  execution.

## Impact

`internal/cron/scheduler.go`, `internal/cron/types.go`, scheduler tests,
`cmd/aurelia/app.go` if the scheduler config is constructed there.
