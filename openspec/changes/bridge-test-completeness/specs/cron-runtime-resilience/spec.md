## ADDED Requirements

### Requirement: A busy bridge probe slot MUST NOT fail a due cron job

The cron liveness check before a job MUST wait for a busy bridge probe slot until its own deadline ends, instead of failing the occurrence on the first busy response. A once job whose liveness check meets a busy slot MUST run, and MUST NOT be deactivated without running.

#### Scenario: Slot released during the wait

- **WHEN** a due once job starts while another probe holds the bridge probe slot, and the slot is released before the liveness deadline
- **THEN** the liveness check succeeds and the job is queried

#### Scenario: Slot never released

- **WHEN** the probe slot stays busy until the liveness deadline ends
- **THEN** the check returns an error that wraps the context error and the busy-slot cause, so logs distinguish "busy" from "not responding"

### Requirement: The bridge ping MUST be bounded

The bridge ping MUST return when its context ends. When the caller sets no deadline, the ping MUST apply a bound of 30 seconds, so that a wedged bridge cannot block a caller indefinitely.

#### Scenario: Caller without a deadline

- **WHEN** the ping is called with a context that has no deadline and the probe slot stays busy
- **THEN** the ping returns after 30 seconds with an error that wraps the deadline and the busy-slot cause
