## ADDED Requirements

### Requirement: Resuming a job restores a runnable schedule
When resuming a recurring cron job that has no next run, the system SHALL compute a future next run from its cron expression and timezone before activating it. It SHALL NOT activate a completed one-shot job; that request SHALL fail with a clear error.

#### Scenario: Resume recurring without next run
- **WHEN** a paused recurring job has no \`next_run_at\` and the owner resumes it
- **THEN** the system SHALL compute a future run, persist it and activate the job

#### Scenario: Resume completed one-shot
- **WHEN** the owner resumes an inactive one-shot job that already completed
- **THEN** the system SHALL reject the operation and leave the job inactive

#### Scenario: Invalid cron expression on resume
- **WHEN** a paused recurring job has an invalid cron expression after a manual edit
- **THEN** the system SHALL fail the resume with an actionable error and leave the job inactive