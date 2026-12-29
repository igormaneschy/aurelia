# cron-approval-notice Specification

## Purpose

Avisar o dono, no chat do job ou, depois de falhas em grupo, no privado, quando um job devido não roda porque sua aprovação deixou de valer; no máximo um aviso pendente por job.

## Requirements

### Requirement: One notice per approval invalidation

The system SHALL queue at most one outstanding notice per job, and only after an approval the job held was removed by a definition change, a policy change, or a definitive cwd revoke.

#### Scenario: Repeated ticks after an invalidation

- **WHEN** a due job is deferred on several scheduler ticks after its approval stopped matching
- **THEN** the owner receives exactly one notice

#### Scenario: Job that was never approved

- **WHEN** a due job has no approval row
- **THEN** no notice is queued

#### Scenario: Transient cwd failure

- **WHEN** the approved cwd is temporarily unavailable
- **THEN** the approval is kept and no notice is queued

#### Scenario: New invalidation after a sent notice

- **WHEN** a job whose earlier notice was sent is invalidated again
- **THEN** a new notice is sent

### Requirement: A removal is never undone by the notice

The system SHALL remove a stale approval even when queuing its notice fails.

#### Scenario: Failed notice write during a policy discard

- **WHEN** the notice write fails after a stale approval was deleted
- **THEN** the approval stays deleted, the job stays deferred, and the old policy does not match again

#### Scenario: Failed notice write during a cwd revoke

- **WHEN** the notice write fails after a definitive cwd revoke
- **THEN** the grant stays revoked and nothing runs

#### Scenario: Failed notice write during a definition edit

- **WHEN** the notice write fails inside the definition trigger
- **THEN** the edit aborts, the old definition keeps its approval, and nothing runs with the new definition

### Requirement: Notices are sent only for active due jobs without approval

The system SHALL send a notice only when the job is active, its next run has passed, and it holds no approval row.

#### Scenario: Edit before the run is due

- **WHEN** an approved job is edited and its next run is in the future
- **THEN** no notice is sent until the run is due

#### Scenario: Leftover row for a job with an approval

- **WHEN** a notice row exists for a job that holds an approval
- **THEN** no notice is sent

#### Scenario: Re-approval before the send

- **WHEN** a notice is queued and the job is approved again before it is sent
- **THEN** no notice is sent

### Requirement: Retries never give up

The system SHALL retry a failed notice with doubling backoff capped at one hour, until it is sent, the job is approved again, or the job is deleted.

#### Scenario: Owner chat keeps failing

- **WHEN** sends keep failing
- **THEN** the notice stays queued and is retried at the one-hour cap

### Requirement: Group failures fall back to the owner

The system SHALL send a notice to the owner's private chat after three failed sends to the job's group.

#### Scenario: Group rejects messages

- **WHEN** three sends to the job's group fail
- **THEN** the next attempt goes to the owner's private chat

### Requirement: Sent state survives a cancelled poll

The system SHALL record a successful send even when the poll is cancelled during the send.

#### Scenario: Shutdown during a send

- **WHEN** the poll is cancelled while a send succeeds
- **THEN** the notice is recorded as sent and is not sent again

### Requirement: Cleanup with the job

The system SHALL remove a job's notice when the job is deleted.

#### Scenario: Job deleted

- **WHEN** a job with a notice is deleted
- **THEN** no notice row remains for it

### Requirement: Notice storage leaves approvals unchanged

The system SHALL NOT change approvals, review revisions or definition fingerprints when it queues, re-arms or sends a notice.

#### Scenario: Queueing a notice

- **WHEN** a notice is queued
- **THEN** approvals, review revisions and fingerprints are unchanged

### Requirement: Notice text

The notice SHALL name the job id and the next step, and SHALL NOT include the prompt, the cwd, the MCP configuration or an error.

#### Scenario: Job created in a group

- **WHEN** the job's target is a group chat
- **THEN** the text names the private chat, where the job shows "Revisar"

#### Scenario: One-shot job whose time has passed

- **WHEN** the job is a one-shot whose run time has passed
- **THEN** the text says the job must be recreated with `/cron once`
