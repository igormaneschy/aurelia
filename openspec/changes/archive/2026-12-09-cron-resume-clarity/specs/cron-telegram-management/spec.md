## MODIFIED Requirements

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