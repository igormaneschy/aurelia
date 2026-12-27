# cron-telegram-management Specification

## Purpose
Permitir que o dono de jobs de cron liste, inspecione e opere seus jobs no Telegram por botões inline, com paginação, confirmação de exclusão e os mesmos limites de autorização da revisão existente.

## Requirements

### Requirement: Cron menu is owner-scoped and paginated
The system SHALL open an inline job menu for `/cron` and `/cron list`, listing only jobs owned by the authenticated sender, with pagination when the list exceeds one page and an actionable empty state. In a group, the menu SHALL list only jobs targeting the current chat and topic, and SHALL tell the owner the full list lives in the private chat.

#### Scenario: Owner opens the menu
- **WHEN** an authorized owner sends `/cron`
- **THEN** the bot SHALL send an inline menu with the owner's jobs and navigation/refresh/close buttons

#### Scenario: Owner has many jobs
- **WHEN** the owner's job count exceeds the page size
- **THEN** the menu SHALL show next/previous navigation and the current page number

#### Scenario: Owner has no jobs
- **WHEN** the owner has no cron jobs
- **THEN** the menu SHALL show an empty state with a creation hint and a close button

#### Scenario: Group menu is scoped to the current topic
- **WHEN** the owner opens the menu in a group
- **THEN** the menu SHALL list only jobs targeting the current chat and topic
- **AND** it SHALL tell the owner the full list is in the private chat

### Requirement: Job detail exposes state and actions
The system SHALL render a job detail with status, schedule, approval state, MCP grant, memory-admin flag, directory and prompt, and SHALL expose only the actions valid for that job. In a group, detail SHALL omit the full directory, sensitive path patterns, and the MCP hash. The detail view SHALL NOT offer Detalhes of itself. Active jobs SHALL offer Pausar, Excluir, and navigation; pending jobs SHALL offer Ativar, Excluir, and navigation.

#### Scenario: Active job
- **WHEN** the owner opens an active job
- **THEN** the detail SHALL offer Pausar, Excluir, and refresh, back, and close actions

#### Scenario: Paused job with a next run
- **WHEN** the owner opens a paused job that still has a next run
- **THEN** the detail SHALL offer resume

#### Scenario: Concluded one-shot job
- **WHEN** the owner opens an inactive one-shot job with no next run
- **THEN** the detail SHALL mark it concluded and SHALL NOT offer resume
- **AND** it SHALL explain that a new `/cron once` is required to run again

#### Scenario: Paused recurring job without a next run
- **WHEN** the owner opens an inactive recurring job with no next run
- **THEN** the detail SHALL offer resume

#### Scenario: Pending review
- **WHEN** the owner opens an unapproved job that can still run
- **THEN** the detail SHALL offer Ativar, Excluir, and refresh, back, and close actions, in the originating chat/topic and in the private chat, and in private chat it SHALL also offer Revisar alongside Ativar
- **AND** it SHALL explain the private-chat requirement for full review details in a group

#### Scenario: Approved job
- **WHEN** the owner opens an approved job in the private chat
- **THEN** the detail SHALL offer approval revocation

#### Scenario: Delete
- **WHEN** the owner taps delete
- **THEN** the bot SHALL require a separate confirmation before removing the job

#### Scenario: Group detail omits sensitive data
- **WHEN** the owner opens a job detail in a group
- **THEN** the detail SHALL omit the full directory, sensitive path patterns, and the MCP configuration hash
- **AND** it SHALL point to the private review for those details

#### Scenario: Job cannot be shown safely
- **WHEN** a job, active or pending, in a group has task text over the display limit, hidden/control characters, or a prompt matching secret/sensitive-path patterns, in a group confirmation, card, or detail
- **THEN** the system SHALL withhold the task text and SHALL point to the private review
- **AND** if the job is pending it SHALL NOT offer "Ativar" there
- **AND** an active job SHALL stay active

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
The system SHALL allow review and approval revocation only in a private chat with the bot; group callbacks SHALL explain the private-chat requirement and SHALL NOT open the approval flow. Activation ("Ativar") on a card posted in the originating chat/topic is a distinct operation from review and revocation and SHALL NOT be restricted to the private chat.

#### Scenario: Review from a group
- **WHEN** an owner taps review in a group
- **THEN** the bot SHALL refuse and explain that review requires the private chat

#### Scenario: Revoke from a group
- **WHEN** an owner taps revoke in a group
- **THEN** the bot SHALL refuse and explain that revocation requires the private chat

#### Scenario: Activation in the originating topic
- **WHEN** the owner taps "Ativar" on an activation card in the originating chat/topic
- **THEN** the system SHALL re-prepare the review from current state and SHALL NOT refuse solely because the chat is not private

#### Scenario: Expired one-shot in private review
- **WHEN** the owner opens a private review for a one-shot whose `RunAt` has passed
- **THEN** the review SHALL state that approval will be rejected and the job cannot be approved, and SHALL NOT state that it may run immediately

### Requirement: Callback data respects Telegram limits
The system SHALL keep callback payloads within Telegram's 64-byte limit for every job, including long scheduled-agent job IDs, and SHALL NOT rely on the full job ID in callback data.

#### Scenario: Long scheduled-agent ID
- **WHEN** a scheduled-agent job has an ID longer than 32 characters and appears in the menu
- **THEN** its detail and delete callbacks SHALL still fit within 64 bytes

### Requirement: Creation confirmation in the originating chat/topic
The system SHALL reply to a created job in the same chat/topic with a human-readable Portuguese confirmation showing the task as actually stored, the schedule, the next run in the owner's profile timezone (falling back to UTC), and the delivery place. The message SHALL name the timezone. Only the job owner SHALL be able to use its buttons; other users SHALL receive a short refusal. The job UUID and cron expression SHALL appear only under Detalhes.

#### Scenario: Active job confirmation
- **WHEN** a job is created and born active from a direct request
- **THEN** the reply in the same chat/topic SHALL be in Portuguese, show the task, schedule, next run in the user's timezone, and delivery place, and offer Pausar/Detalhes/Excluir

#### Scenario: Pending job confirmation
- **WHEN** a job is created but stays pending
- **THEN** the reply in the same chat/topic SHALL be in Portuguese and offer Ativar/Detalhes/Excluir

#### Scenario: UUID and cron expression only under Detalhes
- **WHEN** the owner views a job confirmation or detail
- **THEN** the job UUID and cron expression SHALL appear only under Detalhes

#### Scenario: Non-owner taps a confirmation button
- **WHEN** a user who is not the job owner taps a button on a creation confirmation
- **THEN** the bot SHALL give a short refusal and SHALL NOT change the job

#### Scenario: Automatic approval fails
- **WHEN** automatic approval of a direct-request job fails
- **THEN** the job SHALL stay pending with "Ativar" and the reply SHALL say it is pending and SHALL NOT report it as active

### Requirement: Activation card for pending jobs
The system SHALL post an activation card for jobs created after this change by the agent/CLI that stay pending, posted by the daemon in the originating chat/topic, naming the task, schedule, destination, profile/tool summary, MCP server names, and memory-admin status. Only the job owner SHALL be able to use its buttons. Cards SHALL be persisted as notified and SHALL survive restart.

#### Scenario: Agent or CLI job gets a card in place
- **WHEN** an agent or CLI creates a pending job
- **THEN** the daemon SHALL post an activation card in the originating chat/topic without requiring a private-chat trip or a listing

#### Scenario: Card contents
- **WHEN** an activation card is shown
- **THEN** it SHALL name the task, schedule, destination, profile/tool summary, MCP server names, and memory-admin status

#### Scenario: Non-owner taps a card button
- **WHEN** a user who is not the job owner taps a button on an activation card
- **THEN** the bot SHALL give a short refusal and SHALL NOT change the job

#### Scenario: Card survives restart
- **WHEN** the daemon restarts with a pending job whose card was notified
- **THEN** the notified state SHALL persist and the card SHALL NOT be treated as never sent

#### Scenario: Duplicate card is harmless
- **WHEN** a crash between the Telegram send and the notified record causes the card to be posted twice
- **THEN** the duplicate SHALL be harmless and SHALL NOT change the job's approval state by itself

#### Scenario: Jobs outside activation-card scope
- **WHEN** a pending job comes from a Telegram request, predates this change, or was registered at startup as a scheduled agent
- **THEN** no activation card SHALL be posted for it; a pending Telegram-request job SHALL use its creation reply as the card, with no second card

#### Scenario: Originating chat/topic not authorized
- **WHEN** the originating chat/topic is not one where the owner is authorized
- **THEN** the card SHALL fall back to the owner's private chat

#### Scenario: No authorized destination
- **WHEN** neither the originating chat/topic nor the owner's private chat is an authorized destination
- **THEN** the system SHALL send no card and SHALL log the failure
