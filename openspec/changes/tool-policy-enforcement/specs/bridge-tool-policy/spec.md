# Spec Delta

## Purpose

Defines how the bridge security hook classifies every tool name the PI SDK and extensions can expose, which rules block now and which are recorded for review, and what the audit record of those decisions contains.

## ADDED Requirements

### Requirement: Every exposed tool name has one policy class
The bridge security hook SHALL classify every tool name it can receive, in both the PI SDK lowercase spelling and the configuration capitalized spelling, into exactly one policy class. A name with no entry SHALL be classified `unlisted`. A known class SHALL NOT fall through to allow.

#### Scenario: SDK lowercase name is judged like its configured name
- **WHEN** the SDK requests `read` for a path outside the working directory
- **THEN** the hook SHALL judge it the same way as `Read` for that path

#### Scenario: Unlisted name in the record stage
- **WHEN** a tool name the table does not classify reaches the hook and the record stage is active
- **THEN** the call SHALL be allowed and the audit record SHALL carry rule `unlisted_tool` with decision `would_block`

#### Scenario: Unlisted name in the enforce stage
- **WHEN** a tool name the table does not classify reaches the hook and the enforce stage is active
- **THEN** the call SHALL be blocked with reason `unlisted tool`

#### Scenario: New tool without an entry fails the registry test
- **WHEN** the registry test runs the real SDK tool registry and a registered name has no table entry
- **THEN** the test SHALL fail

### Requirement: Hard rules always block
The hook SHALL block hard-rule violations in every security mode and in both stages. Hard rules cover sensitive credential and state paths and names, daemon integrity, destructive, exfiltration, environment and dangerous-git commands, unsafe make, private URLs, and daemon CLI verbs outside the exact grants listed in design.md D5. A curl or wget call whose every destination is literal loopback is not an exfiltration hard violation; it is judged by the soft rules (design.md D5).

#### Scenario: Read of a credential path in warn mode
- **GIVEN** `security.mode` is `warn`
- **WHEN** the agent calls `read` on a sensitive path
- **THEN** the call SHALL be blocked with a reason

#### Scenario: Bash naming a credential directory
- **WHEN** the agent runs a Bash command whose tokens name `.ssh` or `cron.db`, in either stage
- **THEN** the call SHALL be blocked

#### Scenario: Daemon CLI verb other than add or once
- **WHEN** the agent runs `aurelia cron del <id>`
- **THEN** the call SHALL be blocked in either stage

#### Scenario: Private URL through fetch_content
- **WHEN** the agent calls `fetch_content` with `http://127.0.0.1/`
- **THEN** the call SHALL be blocked in either stage, and a public URL SHALL be allowed

### Requirement: Soft rules are recorded before they are enforced
Soft rules cover Bash outside the `execute_safe` allowlist, shell composition, file paths outside cwd and unlisted tools. The hook SHALL block soft violations only when the effective mode is `block` and `security.soft_rules_enforced` is true (enforce stage). Otherwise it SHALL allow them and record `would_block` (record stage). The flag defaults to `false`.

#### Scenario: Warn mode with the stage flag enabled
- **GIVEN** `security.mode` is `warn` and `soft_rules_enforced` is `true`
- **WHEN** a command violates only a soft rule
- **THEN** the hook SHALL allow it and record `would_block`

#### Scenario: Bash outside the allowlist in the record stage
- **GIVEN** `soft_rules_enforced` is `false`
- **WHEN** the agent runs `ls -la` under `execute_safe`
- **THEN** the call SHALL be allowed and the audit record SHALL carry rule `bash_allowlist` and decision `would_block`

#### Scenario: Bash outside the allowlist in the enforce stage
- **GIVEN** `soft_rules_enforced` is `true` and the effective mode is `block`
- **WHEN** the agent runs `ls -la` under `execute_safe`
- **THEN** the call SHALL be blocked

#### Scenario: Exact telegram react
- **WHEN** the agent runs the exact daemon path followed by `telegram react`, a chat id, a message id and one emoji, without composition
- **THEN** the call SHALL be allowed in either stage

#### Scenario: Exact cron CLI grant
- **WHEN** the agent runs the exact daemon path followed by `cron add` or `cron once`, without composition
- **THEN** the call SHALL be allowed in either stage

### Requirement: Audit record is redacted and reviewable
Each bridge tool decision SHALL be written through the existing audit path with `rule`, `enforcement` and `decision`. Soft decisions SHALL NOT contain command text or an input digest. Bash entries SHALL use a program name from `AUDIT_PROGRAMS` or `other` if any segment is unknown. Block and would-block entries SHALL also be written to a separate enforcement log with the same rotation limits, so allowed traffic cannot evict them.

#### Scenario: Soft decision entry
- **WHEN** a soft rule records a `would_block` decision for a Bash command
- **THEN** the audit line SHALL contain the rule code and the fixed-list program name or `other`, and SHALL NOT contain command text or an input digest

#### Scenario: Bash composition shape
- **WHEN** a Bash command is audited
- **THEN** the audit line SHALL carry a `composition` value from the fixed enum (`simple`, `pipe`, `sequence`, `conditional`, `redirect`, `mixed`, `unknown`), and SHALL NOT carry arguments, text, names or counts

#### Scenario: Enforcement log keeps violations
- **WHEN** many allowed calls are written after a violation
- **THEN** the violation SHALL remain in the enforcement log until its rotation limit is reached

### Requirement: Policy changes keep approvals and grants intact
Changing the stage, the classification table or the audit format SHALL NOT change the cron approval fingerprint, the `SecurityContext` fields, the allowlist output, or the stored `sensitive_paths` and `allowed_outside_cwd` values. The cron CLI grant SHALL keep its current behavior.

#### Scenario: Fingerprint is stable
- **GIVEN** a fixed approval request
- **WHEN** the policy change is applied
- **THEN** its approval fingerprint SHALL equal the value recorded before the change

#### Scenario: Stage flag is not a security context field
- **WHEN** a `SecurityContext` is built for a job
- **THEN** it SHALL have no stage field, and the stage SHALL reach the bridge as a request field
