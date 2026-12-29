## ADDED Requirements

### Requirement: One notice per approval invalidation

The system SHALL queue at most one outstanding notice per job, and SHALL queue it only when an approval the job held stops matching, or when a definitive cwd failure revokes it.

#### Scenario: Repeated ticks after an invalidation

- **WHEN** a due job is deferred on several scheduler ticks after its approval stopped matching
- **THEN** the owner receives exactly one notice

#### Scenario: Job that was never approved

- **WHEN** a due job has no approval row
- **THEN** no notice is queued

#### Scenario: Transient cwd failure

- **WHEN** the approved cwd is temporarily unavailable
- **THEN** the approval is kept and no notice is queued

### Requirement: Notices are sent only for active due jobs

The system SHALL send a notice only when the job is active and its next run time has passed.

#### Scenario: Edit before the run is due

- **WHEN** an approved job is edited and its next run is in the future
- **THEN** no notice is sent until the run is due

### Requirement: Retries never give up

The system SHALL retry a failed notice with doubling backoff capped at one hour, until it is sent, the job is approved again, or the job is deleted.

#### Scenario: Owner chat keeps failing

- **WHEN** sends fail for more than three attempts
- **THEN** the notice remains queued and is retried at the cap interval

### Requirement: Group failures fall back to the owner

The system SHALL send a notice to the owner's private chat after three failed sends to the job's group.

#### Scenario: Group rejects messages

- **WHEN** three sends to the job's group fail
- **THEN** the next attempt goes to the owner's private chat

### Requirement: Notice storage leaves approvals unchanged

The system SHALL store notices in `cron_approval_notices` and SHALL NOT change approvals, review revisions or definition fingerprints when it queues or sends one.

#### Scenario: Queueing a notice

- **WHEN** a notice is queued
- **THEN** approvals, review revisions and fingerprints are unchanged

### Requirement: Notice text

The notice SHALL name the job id and the next step, and SHALL NOT include the prompt, the cwd, the MCP configuration or an error.

#### Scenario: One-shot job whose time has passed

- **WHEN** the job is a one-shot whose run time has passed
- **THEN** the text says the job must be recreated with `/cron once`
