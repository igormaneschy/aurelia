## Status — 2026-11-28

Implementation is **in progress**, uncommitted on `feature/cron-execution-approval`;
this change is not deployed or archived. The OpenSpec artifact status `4/4`
means planning files exist, not that the implementation has passed its gates.

Implemented in the worktree: per-job review and confirmation through private
Telegram, owner-bound expiring single-use review tokens, definition/request
fingerprints, persisted approvals and revocation, dispatch claims, pending-job
queue filtering, and invalidation on job changes. Startup scheduled agents are
bound to the configured default owner so they can be reviewed; without an owner
they are not registered and a warning is logged. CLI creation requires an owner
and cannot approve. The request fingerprint binds the dispatched prompt,
model/provider, tools and security context, but not the assembled persona,
agent prompt or global memory. MCP and unclassified tools are currently blocked
for cron; this is an implementation limitation that must be disclosed during
live acceptance. All cron jobs currently require
review, including jobs that request only read-only capabilities.

Regression coverage exists for job edits and reversal, deletion and ID reuse,
owner checks, replay, policy mismatch, pending one-shot jobs, queue starvation,
changes while a job is running, store restart persistence, legacy backfill,
scheduled-agent startup registration, explicit cwd/agent-profile elevation,
Telegram creation pending review, and CLI rejection of approval. `docs/CRON_APPROVAL.md` describes the proposed
user workflow and explicitly marks it undeployed.

Independent security/backend review is **closed**: earlier PI attempts timed
out, Codex attempts failed because the selected models were not supported, and
an initial review subagent dispatch on 2026-11-28 was blocked by the OpenCode Go
weekly usage limit. The DeepSeek V4 Pro reviews then completed and both
returned **Approved**. The backend review found a duplicate-dispatch gap when the owner
re-approves a once job while it is still running. The fix adds a separate
`definition_revision` that guards completion updates: re-approval no longer
makes the in-flight completion stale, while a definition edit still wins
(`TestReapprovalDuringRunStillAppliesCompletion`,
`TestDefinitionEditDuringRunSkipsCompletion`). The security review raised a
callback-format HIGH that was investigated and rejected: telebot v3.3.8 strips
the `\f<unique>|` prefix before invoking a unique handler
(`update.go:253-263`), the dependency's own test asserts it, and
`TestTelebotUniqueCallbackDeliversBareToken` reproduces it against the handler
contract. `parseCronApprovalToken` also tolerates the raw form defensively. The
security review withdrew that finding as a false positive and returned
**Approved**, with one non-blocking note that startup scheduled-agent refresh
treats the agent file as authoritative. The backend review confirmed the
`definition_revision` fix and returned **Approved**; its remaining notes were
non-blocking and were addressed (owner flag embedded in the pipeline scheduling
examples, timeout and warning ordering in scheduled-agent refresh, redaction
note documented). Live
NAS/Telegram validation is complete and the change was promoted to `main` as
v0.56.0 on 2026-11-28. The OpenSpec change is not archived yet.

## 0. Blocking threat model and implementation design

- [x] 0.1 Inventory all creation, mutation and dispatch paths: Telegram natural-language and slash commands, CLI, agent follow-ups, startup-scheduled agents, store backfill, agent profiles, extension/MCP tools, and Desktop/IPC. `threat-model.md` records the inventory; Desktop/IPC/TUI have no cron surface in this checkout.
- [x] 0.2 Define attacker capabilities and the selected authority boundary for approval verification and job integrity. The user selected product-level confirmation with the daemon, local processes, and store trusted; malicious same-UID processes and direct database tampering are outside that guarantee (see `threat-model.md`). Independent security review remains tracked in 3.2.
- [x] 0.3 Specify authenticated human approval UX, complete review display, owner/group rules, replay protection, pending notification and expiration, invalidation, revocation, and dispatch race semantics. Pending jobs are exposed in `/cron list`; there is no proactive notification. Due one-shot and recurring jobs remain pending until approved.
- [x] 0.4 Define migration and legacy/scheduled-agent handling; approval is never inferred from prompt, cwd, profile, CLI, or historical fields. Read-only jobs also require review; MCP and unknown tools are blocked pending review.
- [x] 0.5 Review the completed detailed design with user before implementation where the trust boundary or product behavior entails a new trade-off. The user confirmed option A on 2026-11-28.

## 1. Regression tests before implementation

- [x] 1.1 Demonstrate prompt-derived cwd, explicit CLI cwd, agent profile and claimed owner cannot authorize an elevated job; cover creation paths and legacy backfill. Coverage includes prompt/explicit cwd, agent profile, legacy backfill, CLI, scheduled-agent startup, and the Telegram `/cron add` path (`TestCronCommandHandler_AddCreatesPendingJob`).
- [x] 1.2 Cover approval by the intended authenticated human, wrong sender/owner, forged CLI approval, stale/replayed callback, full-display limits, and approval binding to exact job fields and effective tool permissions.
- [x] 1.3 Cover approval invalidation, revocation, race with changes/dispatch, missing evidence, and concurrent approvals. The dispatch linearization point is the committed claim.
- [x] 1.4 Cover legacy migration, daemon restart, agent startup refresh, inactive jobs, pending one-shot and recurring jobs; verify no unapproved side effects or lost job.
- [x] 1.5 Test the approved boundary against the agreed attacker capabilities. Direct database modification is documented as outside the selected scope; extension/MCP policy enforcement is tested.

## 2. Implementation (reviews completed; live validation is the deployment gate)

- [x] 2.1 Implement trustworthy grant/definition persistence and authorization verification according to the selected boundary; use atomic updates and fail-closed defaults.
- [x] 2.2 Remove cwd-as-authorization on create/backfill/runtime paths and gate agent profile and extension tool privileges; preserve pending jobs and clear diagnostics.
- [x] 2.3 Implement authenticated human review and confirmation on the selected supported surface, with ownership, replay and complete-display checks.
- [x] 2.4 Make scheduler dispatch, modification, revocation, migration, and scheduled-agent startup obey the authorization contract; preserve one-shot jobs awaiting approval.
- [x] 2.5 Update CLI, status/help, and operational documentation to describe approval workflow and limits; no model-controlled CLI flag can approve a job.

## 3. Validation and promotion

- [x] 3.1 Run targeted regression and race tests, `go build ./...`, `go test ./... -short`, `go vet ./...`, `git diff --check`, and strict OpenSpec validation. Last recorded run 2026-11-28: `go test -race ./internal/cron ./internal/telegram ./internal/pipeline ./cmd/aurelia -short`, `go test ./... -short`, build, vet and strict change validation passed. `git diff --check` checked tracked changes; new untracked files were checked with `gofmt -l` and a trailing-whitespace scan. Re-run all gates after further edits.
- [x] 3.2 Perform explicit security and backend reviews against the validation contract and resolve findings. Both reviews (DeepSeek V4 Pro, 2026-11-28) returned **Approved**. The security callback-format HIGH was withdrawn as a false positive after the telebot contract was verified; the backend duplicate-dispatch HIGH was closed with `definition_revision`. Remaining notes were non-blocking and addressed or documented.
- [x] 3.3 After committing code on the feature branch, deploy to the NAS via `make deploy`; verify the systemd service and test approved, rejected and pending jobs through the actual supported surface. Do not run a local daemon. Deployed 2026-11-28 from feature commit `afa2434`: `aurelia.service` is active and the schema migration created the approval tables/triggers/`definition_revision`. Live Telegram acceptance passed: the approved Bitcoin one-shot ran 19:39–19:40 UTC and delivered (status `success`); a one-shot that became due without approval stayed `review-pending`, with no claim, execution or delivery; an approved-then-revoked one-shot had its approval removed and stayed pending. No cron/approval errors in the journal.
- [x] 3.4 Promote to stable after successful live validation; obtain user approval before merging to main and before version/changelog release bookkeeping. Promoted to `main` as **v0.56.0** on 2026-11-28 after live validation; tag created locally. Push to `origin` pending confirmation.
