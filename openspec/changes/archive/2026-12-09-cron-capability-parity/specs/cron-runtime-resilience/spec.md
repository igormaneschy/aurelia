## ADDED Requirements

### Requirement: Cron request matches the chat capability envelope
The cron runtime SHALL build the effective tool and security context through the same capability-profile resolution used by interactive requests, granting the extension tools permitted by the profile. Memory-admin tools SHALL require an explicit job opt-in in addition to the `privileged` profile. MCP script tools SHALL NOT be granted to cron jobs.

#### Scenario: Execute-safe job receives profile extension tools
- **WHEN** a cron job resolves to the `execute_safe` profile without memory-admin opt-in
- **THEN** it SHALL receive the profile's memory read/write tools and SHALL NOT receive memory-admin tools

#### Scenario: Read-only job receives only memory reads
- **WHEN** a cron job resolves to the `read_only` profile
- **THEN** it SHALL receive the memory read tools and SHALL NOT receive memory write or admin tools

#### Scenario: Privileged job opts into memory admin
- **WHEN** a cron job resolves to the `privileged` profile and `allow_memory_admin` is true
- **THEN** it SHALL receive the memory-admin tools

#### Scenario: Privileged job without opt-in
- **WHEN** a cron job resolves to the `privileged` profile and `allow_memory_admin` is false
- **THEN** memory-admin tools SHALL NOT be granted

### Requirement: MCP access is constrained to approved servers
When a cron job has an MCP server allowlist, every `mcp` gateway call SHALL name a server within that allowlist. The bridge SHALL block calls to servers outside the allowlist, tool calls without a server name, mutating gateway actions, task cancellation, and direct `mcp__*` or script tools. The runtime SHALL fail closed when an allowed server is missing from `mcp.json` or the configuration cannot be read.

#### Scenario: Allowed server call succeeds
- **WHEN** a cron job approved for server `notebooklm` calls `mcp` with `server: "notebooklm"`
- **THEN** the bridge SHALL allow the call

#### Scenario: Server outside the allowlist is blocked
- **WHEN** the same job calls `mcp` with `server: "vault"`
- **THEN** the bridge SHALL block the call and record the reason in the audit log

#### Scenario: Tool call without a server name is blocked
- **WHEN** a cron job with a specific server allowlist calls `mcp` with a `tool` and no `server`
- **THEN** the bridge SHALL block the call and require the server name

#### Scenario: Mutating gateway action is blocked
- **WHEN** a cron job calls `mcp` with an `action` such as install, auth-start, auth-complete or save-script
- **THEN** the bridge SHALL block the call regardless of the server allowlist

#### Scenario: Direct or script MCP tool is blocked
- **WHEN** a cron job attempts to call `mcp__script__*` or another direct `mcp__*` tool
- **THEN** the bridge SHALL block the call and the job SHALL use the `mcp` gateway with an approved server instead

#### Scenario: Allowed server is missing from the configuration
- **WHEN** a job lists a server that is not present in `mcp.json`, or the configuration cannot be read
- **THEN** preparation and review SHALL fail closed and the job SHALL NOT dispatch
