# cron-execution-authorization Specification

## Purpose

Garantir que execuções de cron com efeitos colaterais só ocorram após revisão e autorização explícitas de um humano autenticado, mantendo jobs não aprovados e legados em estado pendente e fail-closed.

## Requirements

### Requirement: Cron execution authorization is independent of job text
The system SHALL require a verifiable human grant before dispatching a cron job with shell execution, filesystem write, or other side effects. A job's prompt, working directory, agent configuration, CLI flags, or caller-supplied identity SHALL NOT by themselves constitute a grant. Only a direct daemon-handled authenticated Telegram update under default permissions may be born approved.

#### Scenario: Prompt requests a working directory
- **WHEN** a job contains `Set cwd to` followed by an existing directory but has no verifiable grant
- **THEN** the system SHALL NOT dispatch the job with write or execution capabilities based on that text

#### Scenario: Agent proposes a follow-up job
- **WHEN** an agent creates a follow-up job using a CLI or tool and requests elevated capabilities
- **THEN** that request SHALL NOT automatically approve the job

#### Scenario: Direct request with default permissions
- **WHEN** the authorized user directly requests scheduling in their own Telegram message, with default permissions, and the job is created by the daemon from that authenticated update
- **THEN** the job SHALL be born active and approved, with the grant recorded through the review/fingerprint/revision mechanism and revalidated at dispatch

#### Scenario: Direct request needing MCP or memory-admin
- **WHEN** the authorized user directly requests a job requiring MCP servers or memory-admin
- **THEN** the job SHALL stay pending until the owner taps "Ativar" in the originating chat/topic

#### Scenario: Direct request with stored MCP server
- **WHEN** the authorized user directly runs `/cron add` with `--mcp-server`
- **THEN** the stored job SHALL stay pending until the owner taps "Ativar"

#### Scenario: Direct request with stored memory-admin
- **WHEN** the authorized user directly runs `/cron add` with `--allow-memory-admin`
- **THEN** the stored job SHALL stay pending until the owner taps "Ativar"

#### Scenario: Forwarded or document or quoted content
- **WHEN** a scheduling request arrives as a forwarded message, or is taken from a document or a quoted message
- **THEN** the resulting job SHALL stay pending and SHALL NOT be born approved

#### Scenario: Privileged effective profile stays pending
- **WHEN** a direct request resolves to a `privileged` effective profile, or to a profile broader than `execute_safe`
- **THEN** the job SHALL stay pending until the owner taps "Ativar" in the originating chat/topic

#### Scenario: CLI cannot claim the direct-request grant
- **WHEN** a job is created through the `aurelia cron` CLI
- **THEN** the system SHALL NOT treat the CLI invocation, its flags, or any topic identifier it carries as a direct-request grant

### Requirement: Human approval binds the reviewed job
Except for a direct request under default permissions, whose authenticated update is the confirmation, the system SHALL present the authorized human with the complete relevant job definition and effective permissions before confirmation through an authenticated interactive surface. It SHALL bind the grant to the reviewed definition and permissions and SHALL reject unauthorized, stale, replayed, or mismatched confirmations.

#### Scenario: Review displays the bound definition
- **WHEN** the human opens a cron review in the private chat
- **THEN** the review SHALL display the prompt, schedule, owner, destination, resolved directory, effective tools, MCP servers and configuration hash, and extension-tool opt-ins before confirmation

#### Scenario: Direct request born active
- **WHEN** a direct request with default permissions creates a job
- **THEN** the authenticated update SHALL serve as the confirmation, the grant SHALL bind the stored definition and effective permissions, and the reply SHALL show the stored task, schedule, next run, and destination right after creation, with the rest under Detalhes

#### Scenario: Group activation card states withheld fields
- **WHEN** an activation card is shown in a group
- **THEN** the card SHALL state explicitly that the directory, sensitive path patterns, and MCP configuration hash were withheld and are available in the private review, and the grant SHALL still bind the withheld fields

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
- **WHEN** the complete relevant definition cannot be presented safely in the private review
- **THEN** the system SHALL refuse approval rather than silently hide the omitted details

#### Scenario: Activation tap re-prepares the review
- **WHEN** the owner taps "Ativar" after a restart or token expiry
- **THEN** the system SHALL re-prepare the review from current state and SHALL NOT refuse solely because the earlier card or token is stale

#### Scenario: Definition or permissions changed since the card
- **WHEN** the job definition or effective permissions changed since the activation card was shown
- **THEN** the system SHALL refresh the card and require another tap before granting

#### Scenario: Late activation of an expired one-shot
- **WHEN** the owner taps "Ativar" on a pending one-shot whose scheduled time has passed
- **THEN** the system SHALL NOT run the job and SHALL tell the owner it expired and ask to reschedule

#### Scenario: Expired one-shot rejected in the approval transaction
- **WHEN** any approval, including private review, is attempted for a one-shot at or after its `RunAt`
- **THEN** `saveApprovalAtRevision` SHALL reject the approval inside the transaction and the job SHALL NOT be confirmed or run

#### Scenario: Activation digest mismatch refreshes the card
- **WHEN** the digest carried by an "Ativar" tap differs from the digest prepared from the current job state
- **THEN** the system SHALL refresh the card and require another tap, using a side-effect-free preparation that allocates no pending token

### Requirement: Unapproved and legacy jobs fail closed
The system SHALL preserve legacy jobs without inferring grants from existing data and SHALL prevent unapproved jobs requesting elevated capabilities from being dispatched. It SHALL expose a pending or blocked state and SHALL NOT report such a job as successfully executed. Pre-existing pending jobs SHALL be neither auto-approved nor mass-announced by this change.

#### Scenario: Legacy job with a stored working directory
- **WHEN** the scheduler encounters a pre-migration job with a stored directory but no verifiable grant
- **THEN** the job SHALL NOT execute with write or shell capabilities until it is approved

#### Scenario: One-shot job becomes due before approval
- **WHEN** a one-shot elevated job is due without a verifiable grant
- **THEN** it SHALL remain visibly pending or blocked and SHALL NOT be marked successfully executed

#### Scenario: Scheduled agent is registered at startup
- **WHEN** startup registers or refreshes a scheduled agent whose requested capabilities require approval
- **THEN** registration SHALL NOT create or restore approval automatically

#### Scenario: Pre-existing pending job after upgrade
- **WHEN** the daemon starts with this change and pending jobs already exist
- **THEN** those jobs SHALL NOT be auto-approved and SHALL NOT be mass-announced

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
The system SHALL authenticate the approving human separately from model-controlled job content and SHALL define the protection and limitations of stored grants and job definitions against the documented attacker model. It SHALL NOT treat a local CLI flag, caller-supplied identity, or a mutable database field alone as proof of human confirmation. The daemon-handled authenticated Telegram update is the only creation-time grant source.

#### Scenario: A local agent invokes an approval command
- **WHEN** an agent process supplies an approval flag or impersonates an owner through CLI arguments
- **THEN** that invocation SHALL NOT by itself create a human grant

#### Scenario: Approval evidence cannot be verified
- **WHEN** approval evidence is missing, corrupted, or unverifiable
- **THEN** the system SHALL block elevated dispatch and surface the failure

#### Scenario: Topic identifier supplied by the agent CLI
- **WHEN** an agent supplies a topic identifier with `aurelia cron add` or `aurelia cron once`
- **THEN** the identifier SHALL be used only for placement of the activation card and SHALL NOT create or imply a grant

#### Scenario: Stored origin flag alone
- **WHEN** a job record carries an origin or placement flag but no verifiable grant
- **THEN** the system SHALL NOT treat that flag as proof of human confirmation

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

### Requirement: Creation requires a parseable, unambiguous, future schedule
The system SHALL create a cron job from a scheduling request only when the schedule is parseable, unambiguous, and in the future. An unparseable, ambiguous, or past schedule SHALL create no job and SHALL ask the user to rephrase.

#### Scenario: Unparseable schedule
- **WHEN** a scheduling request has an unparseable schedule
- **THEN** the system SHALL create no job and SHALL ask the user to rephrase

#### Scenario: Ambiguous schedule
- **WHEN** a scheduling request has an ambiguous schedule
- **THEN** the system SHALL create no job and SHALL ask the user to rephrase

#### Scenario: Past schedule
- **WHEN** a one-shot scheduling request names a time that has already passed
- **THEN** the system SHALL create no job and SHALL ask the user to rephrase

### Requirement: Stored prompts preserve user fidelity
The system SHALL store the user's scheduling prompt preserving its case, accents, paths, and URLs. Schedule parsing SHALL NOT rewrite the stored prompt by lowercasing or stripping accents. For the LLM parsing path, the stored task SHALL be a literal portion of the user's message. A task that is not a whole-word portion, or made only of scheduling words, SHALL create no job; content beyond the scheduling vocabulary SHALL keep the job pending with Ativar.

#### Scenario: Prompt with case, accents, path, and URL
- **WHEN** the user schedules a task whose prompt contains uppercase letters, accented characters, a file path, and a URL
- **THEN** the stored prompt SHALL preserve the case, accents, path, and URL exactly as supplied, for the task portion of the message after removing the scheduling phrase

#### Scenario: LLM-parsed task is not a literal portion
- **WHEN** the LLM parsing path produces a stored task that is not a literal portion of the user's message
- **THEN** the system SHALL create no job and SHALL ask the user to rephrase

#### Scenario: Message holds content beyond the task
- **WHEN** the LLM parsing path extracts a task but the message holds other meaningful words beyond the scheduling vocabulary, such as a negation or a second clause
- **THEN** the created job SHALL stay pending with Ativar
- **AND** the system SHALL NOT auto-approve the possibly truncated task as if it were complete

#### Scenario: Confirmation shows the stored prompt
- **WHEN** the system confirms a created job
- **THEN** the confirmation SHALL show the task as actually stored

### Requirement: Agent and CLI-created jobs always stay pending
A job created by an agent or through the `aurelia cron` CLI SHALL always stay pending until the owner taps "Ativar" on a card posted by the daemon in the originating chat/topic. Under the `execute_safe` bridge profile, the agent SHALL be allowed only the exact daemon executable path followed by `cron add` or `cron once` as a single command without shell composition and without any `$`, backtick, CR, LF, or NUL; `del`, `pause`, `resume`, and `list` SHALL stay blocked for the agent.

#### Scenario: Agent creates a job with default permissions
- **WHEN** an agent creates a job through the CLI using default permissions
- **THEN** the job SHALL stay pending until the owner taps "Ativar"

#### Scenario: Agent uses a blocked CLI subcommand
- **WHEN** an agent under `execute_safe` runs `aurelia cron del`, `aurelia cron pause`, or `aurelia cron resume`
- **THEN** the bridge SHALL block the command

#### Scenario: Agent composes the CLI with shell composition
- **WHEN** an agent runs `aurelia cron add` or `aurelia cron once` composed with shell operators, pipes, or chaining
- **THEN** the bridge SHALL block the command

#### Scenario: Agent runs a blocked list subcommand
- **WHEN** an agent under `execute_safe` runs `aurelia cron list`
- **THEN** the bridge SHALL block the command

#### Scenario: Agent command contains expansion or control characters
- **WHEN** an agent runs `aurelia cron add` or `aurelia cron once` containing `$`, a backtick, CR, LF, or NUL
- **THEN** the bridge SHALL block the command

### Requirement: Approval grant is revoked on definition or policy change, except proven transient unavailability
Um grant de aprovação SHALL ser revogado quando o `definition_hash` ou o `policy_hash` efetivo do dispatch divergir do aprovado. A única exceção é a indisponibilidade transitória comprovada do cwd aprovado, que SHALL preservar o grant sem alterar o claim. Nenhuma outra condição SHALL preservar o grant.

#### Scenario: Policy change revokes the grant
- **WHEN** a lista de ferramentas permitidas ou a configuração de segurança muda depois da aprovação
- **THEN** o `policy_hash` diverge, o grant é revogado e o job exige nova revisão humana

#### Scenario: Proven transient unavailability keeps the grant
- **WHEN** o cwd aprovado está indisponível por erro transitório comprovado no dispatch
- **THEN** o grant permanece armazenado e o claim não é alterado

#### Scenario: Definition change revokes the grant
- **WHEN** a definição do job, incluindo `cwd`, é alterada depois da aprovação
- **THEN** o grant é revogado e o job exige nova revisão humana
