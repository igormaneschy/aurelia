# cron-telegram-management Specification

## Purpose
Permitir que o dono de jobs de cron liste, inspecione e opere seus jobs no Telegram por botões inline, com paginação, confirmação de exclusão e os mesmos limites de autorização da revisão existente.

## Requirements

### Requirement: Cron menu is owner-scoped and paginated
The system SHALL open an inline job menu for `/cron` and `/cron list`, listing only jobs owned by the authenticated sender, with pagination when the list exceeds one page and an actionable empty state.

#### Scenario: Owner opens the menu
- **WHEN** an authorized owner sends `/cron`
- **THEN** the bot SHALL send an inline menu with the owner's jobs and navigation/refresh/close buttons

#### Scenario: Owner has many jobs
- **WHEN** the owner's job count exceeds the page size
- **THEN** the menu SHALL show next/previous navigation and the current page number

#### Scenario: Owner has no jobs
- **WHEN** the owner has no cron jobs
- **THEN** the menu SHALL show an empty state with a creation hint and a close button

### Requirement: Job detail exposes state and actions
The system SHALL render a job detail with status, schedule, approval state, MCP grant, memory-admin flag, directory and prompt, and SHALL expose only the actions valid for that job.

#### Scenario: Active job
- **WHEN** the owner opens an active job
- **THEN** the detail SHALL offer pause, refresh, back and close actions

#### Scenario: Paused job with a next run
- **WHEN** the owner opens a paused job that still has a next run
- **THEN** the detail SHALL offer resume

#### Scenario: Concluded one-shot job
- **WHEN** the owner opens an inactive one-shot job with no next run
- **THEN** the detail SHALL mark it concluded and SHALL NOT offer resume
- **AND** it SHALL explain that a new \`/cron once\` is required to run again

#### Scenario: Paused recurring job without a next run
- **WHEN** the owner opens an inactive recurring job with no next run
- **THEN** the detail SHALL offer resume

#### Scenario: Pending review
- **WHEN** the owner opens an unapproved job that can still run
- **THEN** the detail SHALL offer review in the private chat and SHALL explain the private-chat requirement in a group

#### Scenario: Approved job
- **WHEN** the owner opens an approved job in the private chat
- **THEN** the detail SHALL offer approval revocation

#### Scenario: Delete
- **WHEN** the owner taps delete
- **THEN** the bot SHALL require a separate confirmation before removing the job

### Requirement: Menu actions preserve authorization and ownership
The system SHALL reject callbacks from unauthorized users and SHALL resolve every callback token only within the sender's own jobs. Stale or deleted jobs SHALL return the owner to the current list instead of operating on another job.

#### Scenario: Unauthorized callback sender
- **WHEN** a user outside the allowlist sends a cron menu callback
- **THEN** the bot SHALL deny the action without changing any job

#### Scenario: Token belongs to another owner
- **WHEN** a forged callback token matches no job owned by the sender
- **THEN** the bot SHALL show the sender's list without changing any job

#### Scenario: Job was deleted before the callback
- **WHEN** the owner taps an action for a job that no longer exists
- **THEN** the bot SHALL refresh the list and SHALL NOT fail the whole menu

### Requirement: Review and revoke remain private-chat operations
The system SHALL allow review and approval revocation only in a private chat with the bot; group callbacks SHALL explain the private-chat requirement and SHALL NOT open the approval flow.

#### Scenario: Review from a group
- **WHEN** an owner taps review in a group
- **THEN** the bot SHALL refuse and explain that review requires the private chat

#### Scenario: Revoke from a group
- **WHEN** an owner taps revoke in a group
- **THEN** the bot SHALL refuse and explain that revocation requires the private chat

### Requirement: Callback data respects Telegram limits
The system SHALL keep callback payloads within Telegram's 64-byte limit for every job, including long scheduled-agent job IDs, and SHALL NOT rely on the full job ID in callback data.

#### Scenario: Long scheduled-agent ID
- **WHEN** a scheduled-agent job has an ID longer than 32 characters and appears in the menu
- **THEN** its detail and delete callbacks SHALL still fit within 64 bytes
