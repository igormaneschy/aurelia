## ADDED Requirements

### Requirement: The cron liveness check MUST wait for a probe slot held by another health check

When another health check holds the bridge probe slot, the cron liveness check MUST wait for the slot until its own deadline ends, instead of failing the occurrence on the first busy response. A job whose liveness check obtains the slot before that deadline MUST run.

#### Scenario: Slot freed before the deadline

- **WHEN** a due once job starts while another health check holds the probe slot, and that holder ends before the liveness deadline
- **THEN** the liveness check obtains the slot, the job is queried, and the execution completes with status success

#### Scenario: Slot still busy at the deadline

- **WHEN** the probe slot stays busy until the liveness deadline ends
- **THEN** the liveness check fails with an error that wraps the context error and the busy-slot cause, and the job fails as it did before this change (a once job is still deactivated; the deactivation policy is an open follow-up)

#### Scenario: Completed once job

- **WHEN** a once job completes with status success
- **THEN** the job is inactive with its next run cleared

### Requirement: The bridge ping MUST be bounded by its caller and MUST release the probe slot when the caller's context ends

The bridge ping MUST return when its context ends. When the caller sets no deadline, the ping MUST apply a 30-second bound. When a probe holder's context ends, the holder MUST release the probe slot even if the bridge never answers, so that a waiting ping can obtain it.

#### Scenario: Holder deadline frees the slot

- **WHEN** a probe holder's context ends while its ping is unanswered
- **THEN** the probe slot is released and a waiting ping obtains it once the slot is free

#### Scenario: Caller without a deadline

- **WHEN** the ping is called without a deadline and the probe slot stays busy
- **THEN** the ping returns after 30 seconds with an error that wraps the deadline and the busy-slot cause
