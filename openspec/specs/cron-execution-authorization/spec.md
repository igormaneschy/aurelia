# cron-execution-authorization Specification

## Purpose

Garantir que execuções de cron com efeitos colaterais só ocorram após revisão e autorização explícitas de um humano autenticado, mantendo jobs não aprovados e legados em estado pendente e fail-closed.

## Requirements

### Requirement: Cron execution authorization is independent of job text
The system SHALL require a verifiable human grant before dispatching a cron job with shell execution, filesystem write, or other side-effecting capabilities. A job's prompt, working directory, agent configuration, CLI flags, or caller-supplied identity SHALL NOT by themselves constitute a grant.

#### Scenario: Prompt requests a working directory
- **WHEN** a job contains `Set cwd to` followed by an existing directory but has no verifiable grant
- **THEN** the system SHALL NOT dispatch the job with write or execution capabilities based on that text

#### Scenario: Agent proposes a follow-up job
- **WHEN** an agent creates a follow-up job using a CLI or tool and requests elevated capabilities
- **THEN** that request SHALL NOT automatically approve the job

### Requirement: Human approval binds the reviewed job
The system SHALL present the authorized human with the complete relevant job definition, including prompt, schedule, owner, destination, resolved working directory and effective permissions, before obtaining confirmation through an authenticated interactive surface. It SHALL bind the grant to the reviewed definition and permissions and SHALL reject unauthorized, stale, replayed, or mismatched confirmations.

#### Scenario: Approved recurring job remains unchanged
- **WHEN** the authorized human confirms a recurring job and its bound definition and effective permissions remain unchanged
- **THEN** subsequent runs MAY use the approved capabilities, subject to current security policy

#### Scenario: Job definition or permissions change
- **WHEN** a bound job field or effective permission changes after approval
- **THEN** the prior grant SHALL NOT authorize execution of the changed job

#### Scenario: Details cannot be safely displayed
- **WHEN** the complete relevant definition cannot be presented safely to the human
- **THEN** the system SHALL refuse approval rather than silently hide the omitted details

### Requirement: Unapproved and legacy jobs fail closed
The system SHALL preserve legacy jobs without inferring grants from existing data and SHALL prevent unapproved jobs requesting elevated capabilities from being dispatched. It SHALL expose a pending or blocked state and SHALL NOT report such a job as successfully executed.

#### Scenario: Legacy job with a stored working directory
- **WHEN** the scheduler encounters a pre-migration job with a stored directory but no verifiable grant
- **THEN** the job SHALL NOT execute with write or shell capabilities until it is approved

#### Scenario: One-shot job becomes due before approval
- **WHEN** a one-shot elevated job is due without a verifiable grant
- **THEN** it SHALL remain visibly pending or blocked and SHALL NOT be marked successfully executed

#### Scenario: Scheduled agent is registered at startup
- **WHEN** startup registers or refreshes a scheduled agent whose requested capabilities require approval
- **THEN** registration SHALL NOT create or restore approval automatically

### Requirement: Authorization is enforced at dispatch
The system SHALL check current grants and the complete effective tool capability set before dispatch. It SHALL fail closed when authorization cannot be verified, including on concurrent job modifications or revocation, and SHALL define the dispatch point after which in-flight execution cannot be recalled. It SHALL resolve job identifiers and owner-scoped mutations only within the authenticated owner's scope.

#### Scenario: Approval is revoked before dispatch
- **WHEN** a grant is revoked before the job is dispatched
- **THEN** the system SHALL NOT dispatch the job under that grant

#### Scenario: Agent or extension adds side-effecting tools
- **WHEN** the effective tool set contains side-effecting tools not included in the reviewed grant
- **THEN** the system SHALL block dispatch until the revised permissions are approved

#### Scenario: Job prefix belongs to another owner
- **WHEN** a caller resolves or mutates a job prefix that matches a job owned by another user
- **THEN** the operation SHALL NOT resolve or change that job

#### Scenario: Ambiguous prefix within the owner
- **WHEN** a prefix matches multiple jobs owned by the caller
- **THEN** the system SHALL reject the operation as ambiguous

### Requirement: Approval authority has an explicit trust boundary
The system SHALL authenticate the approving human separately from model-controlled job content and SHALL define the protection and limitations of stored grants and job definitions against the documented attacker model. It SHALL NOT treat a local CLI flag, caller-supplied identity, or a mutable database field alone as proof of human confirmation.

#### Scenario: A local agent invokes an approval command
- **WHEN** an agent process supplies an approval flag or impersonates an owner through CLI arguments
- **THEN** that invocation SHALL NOT by itself create a human grant

#### Scenario: Approval evidence cannot be verified
- **WHEN** approval evidence is missing, corrupted, or unverifiable
- **THEN** the system SHALL block elevated dispatch and surface the failure
