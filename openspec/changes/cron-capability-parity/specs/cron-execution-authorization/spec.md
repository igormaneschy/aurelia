## MODIFIED Requirements

### Requirement: Human approval binds the reviewed job
The system SHALL present the authorized human with the complete relevant job definition, including prompt, schedule, owner, destination, resolved working directory, effective permissions, MCP server allowlist, MCP configuration hash and extension-tool opt-ins, before obtaining confirmation through an authenticated interactive surface. It SHALL bind the grant to the reviewed definition and permissions and SHALL reject unauthorized, stale, replayed, or mismatched confirmations. A change to any bound MCP server entry or to the granted extension-tool surface SHALL invalidate the grant.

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

### Requirement: Authorization is enforced at dispatch
The system SHALL check current grants and the complete effective tool capability set before dispatch. It SHALL fail closed when authorization cannot be verified, including on concurrent job modifications or revocation, and SHALL define the dispatch point after which in-flight execution cannot be recalled. It SHALL resolve job identifiers and owner-scoped mutations only within the authenticated owner's scope. It SHALL verify the MCP server allowlist and configuration hash, and SHALL fail closed when a listed server is missing from the configuration or the configuration cannot be read.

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

## ADDED Requirements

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
