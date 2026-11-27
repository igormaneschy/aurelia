## Context

See `proposal.md` — Why. The three defects share one property: a successful-looking
result is produced from state that was never validated for this user/session.
The current contracts are:

- `runlog.Latest(ctx, chatID, threadID)` selects the newest row regardless of
  `user_id`; `buildLastRunStateSection` injects its checkpoint.
- `handleFollowUp` returns `result: "no active session"` when there is no
  session, and Go treats any non-error result as success before sending
  “Adicionado à fila” and confirming the message.
- `resolveSessionManager` logs “session not found” and calls
  `SessionManager.create(cwd)`; Go then adopts the new `session_file` in
  `handleSystemEvent`.

Constraints: no schema migration (run_journal already has `user_id` and
`idx_run_journal_user_started`); PI session files remain PI-owned; the NDJSON
protocol stays backward compatible for callers that do not use the new fields;
desktop and Telegram share the same Go pipeline.

## Goals / Non-Goals

**Goals:**

- A checkpoint can only be surfaced to the user who produced it, or through an
  explicit chat-wide/owner path.
- A queued follow-up is reported as queued only after the bridge confirms it.
- An explicitly requested resume that cannot be opened fails visibly and never
  silently rotates the conversation.
- Unit and bridge-contract tests cover two users in one thread, legacy rows,
  deleted/corrupt session files, and both follow-up outcomes.

**Non-Goals:**

- Redesigning fallback/provider session behavior (AUR-004) or choosing whether
  fallback must preserve the primary session.
- Lifecycle/stats/cost semantics, TokenGuard GC, TTL/GC, nudge timing.
- Desktop UX parity, explicit cancel, or cross-surface transcript sharing.
- Adding a durable continuity store; ai-memory remains the durable handoff
  source.

## Decisions

### D1 — Add `LatestForUser` and make chat-wide access explicit

Add `LatestForUser(ctx, chatID, threadID, userID)` to the `runlog.Store`
interface in `internal/runlog/store.go` **and** implement it on `SQLiteStore`
with `WHERE chat_id=? AND thread_id=? AND user_id=?`, same ordering
(`started_at DESC, rowid DESC`). Callers receive the `runlog.Store` interface,
so updating only `SQLiteStore` would not compile; update every fake/mock store
as well. Keep `Latest` as the explicit chat-wide legacy/owner query and
document that callers must choose deliberately.

Callers:

- `prompt_builder.buildLastRunStateSection` → `LatestForUser` when `userID != 0`.
- `telegram/commands.go` status and run-detail paths → `LatestForUser` using the
  command sender; owner-only/chat-wide views may keep `Latest`.
- `cmd/aurelia/tui_handler.go` status → the persona/user resolved for the
  Desktop/TUI-namespace request, not `0`.

Legacy rows with `user_id=0` are not returned by `LatestForUser`. This is
intentional: an old row cannot be attributed safely. The explicit `Latest` path
remains available for owner diagnostics.

Alternative considered: infer ownership from `cwd`/thread. Rejected — the same
thread can legitimately host multiple users and cwd is not an identity.

### D2 — Typed follow-up outcome; no success text without confirmation

Change the bridge's follow-up reply to a structured result instead of relying
on prose. Minimum shape:

```json
{ "event": "result", "content": "follow-up queued", "follow_up_status": "queued" }
{ "event": "result", "content": "no active session", "follow_up_status": "no_active_session" }
```

`follow_up_status` is additive; old callers that only read `content` keep
working. Go derives the terminal outcome from event type plus status:
`result` + `queued`, `result` + `no_active_session`, or an `error` event.

Behavior in `pipeline.go` `concurrentEnqueue`:

- `queued` → send “Adicionado à fila” and confirm the message (current UX).
- `no_active_session` → do **not** send the queue text and do **not** confirm.
  Return a typed `ErrNoActiveSession` to the caller.
- `error`/transport error → no queue text; document-targeted follow-ups keep
  their existing hard error.

Trade-off: the preferred alternative is to reclassify `no_active_session` as a
new turn when the run slot is free. This change does **not** do that
automatically, because the follow-up path may carry images/attachments whose
replay semantics differ from a fresh turn and a just-finished run can race the
slot check. Instead the user gets an actionable “a sessão anterior já terminou;
reenvie como novo pedido” error with the original text still in the chat. A
future change can add explicit reclassification once attachment replay and the
slot race are designed. This is a deliberate, visible trade-off, not a hidden
fallback.

### D3 — Distinguish explicit resume from session creation

This change applies to an **explicit `opts.resume` only**. `Continue` /
`lastSessionID` (implicit continuation) is not automatically an explicit
resume, and its behavior is out of scope for this change. `resolveSessionManager`
checks `opts.resume`: when non-empty, resolution order stays cached file →
direct path → session-ID match. If none of those resolve or open successfully,
return/emit a structured error:

```json
{ "event": "error", "code": "session_resume_missing", "message": "..." }
```

Do not call `SessionManager.create` in that explicit-resume-missing branch.
The existing behavior for requests without `opts.resume` (first turn, `/new`,
`persist_session=false`) remains unchanged; implicit `Continue`/`lastSessionID`
is out of scope and is not treated as an explicit resume by this design.

Go: `query_execute` maps the code to a sentinel `ErrSessionResumeMissing` and
leaves `session.Store` untouched. `handleSystemEvent` therefore has no new
`session_file` to adopt. The reply is a distinct cold-resume message, not a
generic provider error and not a silent continuation.

Corrupt files are treated like missing: opening fails, the original file is
left in place, and the structured code is returned.

Alternative considered: return a warning and continue with a new session.
Rejected — that is exactly the silent adoption being fixed, and it makes the
next turn answer without the promised context.

### D4 — Protocol and bundle compatibility

`follow_up_status` and `code` are new fields on `internal/bridge.Event`
(`FollowUpStatus`, `Code`). `normalizeEvent` in `internal/bridge/events.go` MUST
apply an allowlist and bounded normalization: `follow_up_status` ∈
{`queued`, `no_active_session`} (anything else becomes empty/`unknown`) and
`code` ∈ {`session_resume_missing`} (anything else becomes empty). Arbitrary
bridge enums MUST NOT cross the Go boundary. Add coverage in
`internal/bridge/event_test.go` for valid, missing, hostile and oversized
values. Go treats missing fields conservatively: missing `follow_up_status`
keeps the old behavior only for non-`no_active_session` results; a
`session_resume_missing` code is honored only after normalization. The bridge
bundle must be rebuilt and synced to `internal/bridge/bundle.{ts,js}` when
`bridge/index.ts` changes.

## Risks / Trade-offs

- **Legacy rows disappear from user-scoped status** → intended; owner/debug can
  still use the explicit chat-wide query. Migration of old rows is out of scope
  and would require attribution data that does not exist.
- **Follow-up UX now shows an error where it used to show “queued”** → this is
  the correction. The message must include a clear next action, and the original
  user text remains available for resend.
- **A resume-missing turn produces no answer** → acceptable; the alternative is
  answering from a session the user did not ask for. `/new` is the explicit
  recovery path.
- **Bridge result-shape change breaks a caller that compares exact prose** →
  keep `content` unchanged for `follow-up queued` and add the field; update Go
  tests to assert the field, not only prose.
- **TUI user resolution** → use the same persona resolution as the rest of the
  TUI handler; do not guess `os.Getuid()`.

## Migration Plan

1. Land the user-scoped query and callers first (read-only behavior change).
2. Land the bridge typed outcomes and resume handling, rebuild the bundle, then
   update Go callers in the same change.
3. Rollback is code-only: revert the change; no data migration or pointer
   rewrite is performed.
4. Live validation (future gate, requires Igor's approval): two Telegram users
   in one topic, a deleted `session_file`, and a document follow-up after the
   run has ended.

## Open Questions

None that change the specs or task breakdown. Whether to auto-reclassify
`no_active_session` as a new turn is explicitly deferred and recorded above.
