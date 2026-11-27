## Why

Three confirmed integrity gaps can make a conversation continue from the wrong
state: the latest runlog row is selected by chat/thread (so another user's
checkpoint can enter the prompt), concurrent follow-ups (text and/or document)
are acknowledged before the Bridge confirms they were queued, and a missing
explicit resume target silently creates and adopts a new PI session. Each can mislead the user about what the
assistant knows or accepted.

## What Changes

- Add a user-scoped latest-run query (`LatestForUser`) and use it in prompt
  recovery, `/status`, and Desktop status paths; keep chat-wide access explicit
  for genuinely chat-scoped/owner callers. No schema migration: `run_journal`
  already stores `user_id` and has `idx_run_journal_user_started`.
- Define a typed follow-up result for concurrent follow-ups in general (text
  and/or document): only `follow_up_status == "queued"` is acknowledged as
  queued, with compatible `content`; `no_active_session` is a distinct outcome. The Go caller MUST NOT
  send a queue confirmation or confirm the message unless the Bridge returned
  the queued outcome.
- Define explicit resume-missing behavior: when a caller explicitly supplies a
  `session_file` that cannot be opened, the Bridge returns a structured
  `session_resume_missing` error and does not create/adopt a new session; the Go
  layer preserves the previous pointer and surfaces the structured flag.
  Explicit `/new` continues to create a session.
- **No behavior change** for requests without `opts.resume` (`/new`, first turn,
  `persist_session=false`): a new session is still created normally. Implicit
  `Continue`/`lastSessionID` is out of scope and remains unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `pi-sdk-bridge`: follow-up acknowledgement becomes typed/validated; an
  explicit resume that cannot be opened fails with `session_resume_missing`
  instead of silently creating a session.
- `long-session-ux`: last-run recovery/checkpoint selection becomes
  user-scoped; an explicit resume-missing outcome preserves the prior pointer
  and is surfaced as a distinct cold-resume error rather than silent rotation.

## Impact

- Go: `internal/runlog/store.go` (interface + fakes/mocks),
  `internal/runlog/store_sqlite.go`, `internal/bridge/events.go` (Event fields
  and NDJSON normalization), `internal/pipeline/prompt_builder.go`,
  `internal/pipeline/pipeline.go`, `internal/pipeline/query_execute.go`,
  `internal/telegram/commands.go`, `cmd/aurelia/tui_handler.go`, session store
  error/flag plumbing.
- Bridge: `bridge/index.ts` (`handleFollowUp`, `resolveSessionManager`),
  rebuilt `bridge/bundle.js` and `internal/bridge/bundle.{ts,js}`.
- Tests: Go unit/regression for two users in one chat/thread and legacy rows;
  bridge tests for follow-up outcomes and resume-missing; prompt/status tests;
  bundle sync and `git diff --check`.
- Compatibility: NDJSON protocol gains a structured error code/flag; existing
  callers that omit an explicit resume are unaffected. No data migration.
- Out of scope: fallback-session divergence (AUR-004), lifecycle/cost metrics
  (AUR-005), TTL/GC and nudge semantics (AUR-007/008/010), Desktop UX/parity
  (AUR-012–023), cron hardening (AUR-024+).
