## Context

The current scheduler creates jobs through Telegram, the CLI, and scheduled agent registration. The CLI directly opens the same SQLite cron store as the daemon (`cmd/aurelia/cron_cli.go`); the agent may be instructed to invoke this CLI. Existing job `cwd` values can have originated from prompt extraction or startup backfill and carry no provenance. Agent profiles can also request privileged capabilities. Resolving only the prompt-extraction path would leave other elevation paths.

## Decisions

1. **Authorization is separate from job intent.** The agent may propose a job, cwd and capabilities; none is an approval. Approval binds a single job to a human-reviewed definition, effective permission set, cwd, owner, delivery destination, and schedule. When a bound field or effective policy changes, fail closed pending renewed review. An explicit agent profile or `--cwd` is not an exception.
2. **Human approval is interactive.** Present the job's prompt, schedule, owner/destination, resolved directory and effective capabilities, clearly marking shell execution and filesystem writes. Use a trusted authenticated product interaction, not a model response, free-form prompt, CLI `--approve`, or caller-supplied user ID. Reject stale, replayed, foreign-user, or mismatched approvals. Display escaping, length limits and truncation must never hide information being authorized: refuse approval if the complete relevant definition cannot be reviewed.
3. **Legacy is unapproved.** Existing jobs and scheduled agents do not inherit approval from a cwd, a profile or startup backfill. Preserve their data but do not execute them with unapproved elevated capabilities. An unapproved requested execution must have a visible pending/blocked state, not a silent successful run with fewer tools.
4. **Every execution is checked.** Authorize from current authoritative state at the execution boundary, including just before dispatch; tests must cover concurrent changes/revocation and restart. Atomicity and the point after which cancellation cannot retract an already dispatched tool call must be explicit in the detailed design. Apply policy to all effective tools, including extension/MCP tools and agent overrides, rather than relying only on profile labels.
5. **Separate human identity from local process identity.** Telegram sender identity must be verified via the existing authenticated update path and scoped to the job owner; choose the precise approval surface only after reviewing group, callback, replay, and owner semantics. Desktop's local UID authentication alone may not distinguish an agent process running as the same OS user. It must not be advertised as a secure approval surface without an independently established boundary. Telegram-first is an acceptable initial implementation, provided unsupported surfaces cannot approve.

## Selected security scope (user confirmed)

On 2026-11-28 the user selected product-level confirmation (option A in `threat-model.md`), followed by live validation on the NAS. The local daemon, machine, store, credentials and same-user shell are trusted within this initial scope; this is **not** a security boundary against malicious local processes. Privileged OS isolation remains a separate future workstream. Approval must nevertheless bind the full reviewed job and effective privileges, and model-controlled prompt text or CLI arguments cannot themselves be treated as human confirmation.

## Security boundary and outstanding review gate

The daemon and CLI share OS identity and a writable SQLite store. A database boolean, digest, opaque ID, or secret available to the same agent process is not sufficient against a process that can modify the database or invoke arbitrary same-user commands. Bridge tool filters are not an OS sandbox. The selected scope therefore treats local processes, the daemon and its store as trusted and does **not** promise durable human authorization against same-UID shell adversaries. `threat-model.md` records the NAS observations, alternatives and this limitation; stronger OS isolation remains separate future work.

Implementation in the feature worktree has begun, but independent security and backend review remains a gate **before deployment**, not a completed pre-implementation step. Review must cover the selected product-level boundary, CLI calls, symlink/path changes, agent config edits, approval and dispatch concurrency, and restart. If the implementation cannot uphold that selected boundary, fail closed rather than claim it does. Independent review attempts have not yet succeeded; see `tasks.md`.

## Initial implementation: tool scope and dispatch point

For this first implementation, cron explicitly denies the `mcp` proxy and `mcpScript` and refuses unclassified agent tool names; supported built-in and web tools are shown in review. The bridge may append web utilities, so the UI warns about network access. MCP-enabled jobs are deferred, not silently treated as read-only. This is a functional limitation, not a claim that arbitrary web access is harmless.

Dispatch is linearized by a database transaction that verifies the current active job revision and grant and commits a dispatch claim. Revocation or pause committed before that claim prevents it; a change after the claim does not cancel the in-flight run. A crash after the claim but before bridge submission may lead to a later retry; exactly-once external effects are not guaranteed. Tests and security review must validate the boundary across SQLite connections and distinguish it from physical bridge execution.

Run completion (recording the execution and advancing or deactivating the job) is guarded by a separate definition revision, not by the approval/review revision. Re-approving the same definition while a run is in flight must not make the completion stale and re-dispatch a one-shot job; editing the definition or pausing still wins over the stale completion.

## Approval lifecycle and compatibility

- Human reviews the exact proposed job and permission scope; no automatic approval from follow-up jobs. Recurring jobs reuse approval only while their bound definition and authorization remain valid.
- The request fingerprint binds the dispatched job prompt, model/provider, effective tools and security context. The assembled system prompt (persona, agent prompt, global memory) is deliberately excluded: it changes independently, is not displayed in the review, and is not an authorization input. Model or security-policy changes require renewed review; a persona/memory edit does not. The definition fingerprint binds the raw stored prompt while the review displays the redacted form that is dispatched; changing only a secret inside the prompt invalidates approval even when the displayed text looks identical.
- Scheduled agents are registered against the configured default owner so the human can review them; registration never creates approval. Each startup refreshes the job definition from the agent file; a changed definition invalidates any prior approval and requires review, while an unchanged definition keeps it. Without a configured owner the agent is not registered and a warning is logged, instead of creating a job that could never be approved or seen.
- Revocation, modification and concurrent dispatch semantics need explicit transactional tests. A due one-shot job awaiting approval must not be discarded as successfully executed.
- The current implementation requires approval for **all** cron jobs, including read-only requests; it does not yet provide an automatic read-only exception. MCP and unknown tools are blocked; supported web utilities retain network access. The actual extension/tool surface and these limits still require independent review.
- Treat cwd canonicalization and symlink/TOCTOU as part of the security design; approval of a path is not an OS sandbox, and shell/network effects must be described honestly.
- A fresh deployment or migration must not reactivate existing unapproved jobs, including automatic registration of configured agents. Do not rely on the report that there are no active jobs as a data migration precondition.

## Validation contract

- A prompt containing `Set cwd to ...`, a forged `--cwd`, an agent profile or a CLI-supplied user ID cannot itself produce an approved write/shell execution.
- Given a requested elevated job, no dispatch occurs before the authorized human confirms the exact reviewed definition; approved recurring runs work under the approved scope.
- Unauthorized sender, wrong owner, replay, changed prompt/cwd/profile/tools/destination/schedule and missing/corrupt authorization all fail closed; approval and edits racing with dispatch cannot approve an unreviewed definition.
- Restart, migration, due one-shot jobs, and scheduled-agent registration preserve pending/blocked semantics without silently deleting work or executing unapproved actions.
- A test demonstrates enforcement against the concrete agreed threat model, including direct store access where in scope; unsupported same-UID threats are explicitly documented rather than claimed mitigated.
- Go tests, race tests for authorization/dispatch, build, vet, strict OpenSpec validation, specialist security/backend review, and live NAS/Telegram validation are required before promotion. No local daemon deployment.
