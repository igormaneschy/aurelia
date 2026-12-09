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
The system SHALL present the authorized human with the complete relevant job definition and effective permissions before confirmation through an authenticated interactive surface. It SHALL bind the grant to the reviewed definition and permissions and SHALL reject unauthorized, stale, replayed, or mismatched confirmations.

#### Scenario: Review displays the bound definition
- **WHEN** the human opens a cron review
- **THEN** the review SHALL display the prompt, schedule, owner, destination, resolved directory, effective tools, MCP servers and configuration hash, and extension-tool opt-ins before confirmation

#### Scenario: Approved recurring job remains unchanged
- **WHEN** the authorized human confirms a recurring job and its bound definition, MCP configuration and effective permissions remain unchanged
- **THEN** subsequent runs MAY use the approved capabilities, subject to current security policy

#### Scenario: Job definition or permissions change
- **WHEN** a bound job field or effective permission changes after approval
- **THEN** the prior grant SHALL NOT authorize execution of the changed job

#### Scenario: MCP configuration changes
- **WHEN** an entry for an allowed MCP server changes in `mcp.json` after approval
- **THEN** the prior grant SHALL NOT authorize execution and the job SHALL require renewed review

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
The system SHALL check current grants and the complete effective tool capability set before dispatch. It SHALL fail closed when authorization cannot be verified, including on concurrent modifications or revocation, and SHALL define the dispatch point after which in-flight execution cannot be recalled. Owner-scoped identifiers SHALL resolve only within the authenticated owner's scope.

#### Scenario: MCP configuration cannot be verified
- **WHEN** an approved server is missing from the configuration or `mcp.json` cannot be read
- **THEN** dispatch SHALL fail closed and the job SHALL remain pending review

#### Scenario: Approval is revoked before dispatch
- **WHEN** a grant is revoked before the job is dispatched
- **THEN** the system SHALL NOT dispatch the job under that grant

#### Scenario: Agent or extension adds side-effecting tools
- **WHEN** the effective tool set contains side-effecting tools not included in the reviewed grant
- **THEN** the system SHALL block dispatch until the revised permissions are approved

#### Scenario: MCP call targets a server outside the grant
- **WHEN** a dispatched job attempts to call an MCP server outside the approved allowlist
- **THEN** the bridge SHALL block the call and the execution SHALL record the failure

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

### Requirement: MCP and memory-admin capabilities are granted explicitly
A cron job SHALL receive MCP access only when its stored `mcp_servers` list is non-empty. The reviewed grant SHALL include the resolved MCP server names and a hash of their current configuration. Memory-admin tools SHALL require the `privileged` profile and an explicit `allow_memory_admin` opt-in; they SHALL NOT be inherited from the profile alone. MCP script tools SHALL NOT be granted to cron jobs.

#### Scenario: Job without MCP servers
- **WHEN** a cron job has an empty `mcp_servers` list
- **THEN** the MCP proxy SHALL be denied and the job SHALL NOT call any MCP server

#### Scenario: Job with specific MCP servers
- **WHEN** a cron job lists specific MCP servers and the human approves the reviewed grant
- **THEN** only the listed servers SHALL be callable and other configured servers SHALL remain blocked

#### Scenario: Job with the wildcard server grant
- **WHEN** a cron job lists `*` as its MCP grant
- **THEN** the review SHALL display every configured server and the grant SHALL bind the current full MCP configuration hash

#### Scenario: Memory admin without opt-in
- **WHEN** a cron job uses the `privileged` profile without `allow_memory_admin`
- **THEN** memory-admin tools SHALL NOT be granted

#### Scenario: Existing approvals after the grant surface changes
- **WHEN** the daemon starts with the new capability-grant version and an approval recorded under the previous tool surface exists
- **THEN** that approval SHALL be discarded and the job SHALL remain pending review
