## Why

AUR-028 (`.specs/project/REVIEW_2026_11.md`) identifies a trust-boundary problem: cron derives a working directory from job prompt text and treats it as authority for `execute_safe`. `CreateJob` persists the extracted value and store initialization backfills legacy jobs, so a stored cwd does not prove human authorization. The CLI is also callable by an agent, so an explicit `--cwd` is not evidence of consent.

The user confirmed on 2026-11-28 that jobs without verifiable authorization must not receive execution capabilities, including legacy jobs, and that human confirmation must show the directory and permissions. The user reports no active jobs at present; migration must nevertheless safely handle existing persisted jobs.

## What Changes

- Separate a job's requested working directory and capabilities from human-granted authorization. A prompt, cwd, agent profile, CLI flag, or claimed owner alone cannot grant execution or write capabilities.
- Require an authenticated human to approve a specific, fully described job and its effective permissions through an interactive product surface. The current implementation requires review for all jobs, including read-only jobs; unapproved jobs remain pending. MCP and unclassified tools are blocked in the initial implementation.
- Bind approval to the job and security-relevant definition; edits or changed effective privileges invalidate it. Recheck immediately before execution and fail closed if authorization cannot be verified.
- Treat legacy jobs as unapproved. Do not delete, silently approve, or run them with write/shell permissions during migration. Avoid silently degrading a job whose requested work needs those permissions.
- Establish and test the selected product-level authority boundary: the current CLI and daemon both open `cron.db`, and agent-created shell commands may run under the daemon's OS identity. A writable database flag or an unauthenticated CLI approval command alone is not proof of human consent. The user accepted a trusted-local-process scope; this change does not provide isolation against malicious same-UID code. Independent review of the implemented boundary is still required before deployment.

## Capabilities

### New Capabilities

- `cron-execution-authorization`: explicit human authorization for cron jobs requesting execution or write capabilities.

### Modified Capabilities

None identified among the existing canonical OpenSpec capabilities.

## Impact

Cron creation, storage/migration, scheduler, runtime, agent-schedule registration, Telegram approval and CLI. Existing jobs need explicit review; prompt-derived cwd alone no longer authorizes execution. The feature implementation is in progress; security/backend review and NAS live validation remain required before deployment/promotion. No assumption that the existing bridge policy provides an OS sandbox.

## Out of Scope

Other `runtime-cron-hardening` findings, arbitrary command-by-command approvals, multi-SDK, and retroactive validation of user-reported inactive jobs. Desktop approval is not presumed available until its authentication and impersonation boundary is established.
