## Context

See proposal.md — Why. Current contracts:

- **AUR-004:** `executeQuery` falls back to `tryQueryFallback` on retryable
  provider errors; `tryQueryFallback` builds `fallbackReq` with
  `Options.Resume = ""`, `Options.Continue = false`
  (`internal/pipeline/query_execute.go`); `handleSystemEvent`
  (`internal/pipeline/pipeline.go`) unconditionally adopts `ev.SessionFile`
  into `session.Store`. The `pi-resilience` spec already documents
  primary-preservation. `session-continuity-integrity` (v0.55.6) added a
  `ErrSessionResumeMissing` early-return that refuses fallback for
  `session_resume_missing` — that stays. No protocol change intended.
- **AUR-009:** `retryAfterProcessDeath` (`internal/pipeline/process_death_retry.go`)
  restarts the query on the active session but does not carry accumulated
  `partialAssistant` from before process death into the retry aggregation,
  and does not reset `loopDetect`; `long_session_telemetry` reports
  aggregates over the run.
- **AUR-010:** `session.Store.MarkLongSessionNudged` is called before
  `SendText` (`internal/session/store.go`, `internal/pipeline/session_lifecycle.go`);
  the one-shot claim cannot be released; startup does not evaluate nudge
  eligibility. `app.go` session restore/GC exists at startup.
- **AUR-007:** `GetSessionWithState`/`SetCwd` touch `lastSeen`/`cwdSeen`
  without persisting; `persistLocked` runs on writes/GC; session store
  already serializes snapshots.

## Goals / Non-Goals

**Goals:**

- Provider fallback never silently replaces the user's primary session
  pointer; primary session preserved; fallback is turn-scoped; return with
  checkpoint (AUR-004).
- Retry after process death loses no emitted text and resets loop safety
  (AUR-009).
- One-shot nudge cannot be lost on delivery failure and is evaluated at
  startup (AUR-010).
- Touch state (`lastSeen`/`cwdSeen`) survives restart without corrupting the
  snapshot (AUR-007).
- No schema migration, no bridge NDJSON protocol change, no behavior change
  for `/new`, first turn, `persist_session=false`, or `session_resume_missing`.

**Non-Goals:**

- AUR-008 pointer TTL vs `session_file` validity — **blocked pending product
  decision** (not in this design).
- Changing fallback provider selection or error classification (AUR-004 is
  only about preserving the session, not which provider answers).
- Context-observability hardening (AUR-005/006/045/046), cron, desktop.

## Decisions

### D1 — Preserve the primary session across provider fallback (AUR-004)

**Invariant CONFIRMED by the user 2026-11-27** (proposal Open question 1,
option a); matches documented pi-resilience behavior.

- The primary session and its pointer in `session.Store` are not sacrificed.
  Clearing `Resume`/`Continue` on the *transient fallback request object* is
  consistent with pi-resilience (the fallback message uses a fresh session
  for that turn — PI SDK sessions are not portable across providers); it is
  not itself the defect. The defect is adoption: `handleSystemEvent` adopts
  the fallback run's `session_file`, replacing the stored primary pointer.
- Fix: suppress adoption of fallback-session output; keep the pre-fallback
  primary pointer in `session.Store`. `usedFallback` already exists in the
  pipeline/runlog; carry it into terminal handling so `handleSystemEvent`
  does not apply fallback-session events to the stored primary pointer. On
  the next message, re-read the preserved primary and resume with checkpoint
  (pi-resilience: provider recovered → back to primary, new session if
  necessary).
- Does not interfere with the v0.55.6 `ErrSessionResumeMissing` early return:
  resume-missing never reaches `tryQueryFallback`.
- Alternative considered: warn-and-keep-new-fallback-session (current
  behavior). Rejected — it is exactly the silent divergence AUR-004 records
  against the documented invariant.

### D2 — Process-death retry: preserve partial + reset loop detector (AUR-009)

- Carry the `partialAssistant` accumulated before process death into the retry
  aggregation (append semantics; no duplication of text already surfaced).
- Create a fresh `loopDetector` for the retry run (and clear any
  pending steering artifacts derived from the dead run); loop detection in
  the retry is independent. Alternative (reuse detector) rejected — leaks
  state across runs and produces false positives in the retry.

### D3 — Nudge claim only after delivery; startup evaluation (AUR-010)

- Reorder: evaluate eligibility → send → claim `MarkLongSessionNudged` only
  on `SendText` success; on failure release/undo the claim. If claim-then-send
  ordering is required for exactly-once, wrap in a transaction with explicit
  release on send error — never silently consume.
- Add startup evaluation pass at daemon boot (and cold-restart session
  restore): evaluate pending nudges once, after session store is loaded.
- Alternative (keep claim-first) rejected — loses the one-shot nudge on send
  failure, exactly AUR-010.

### D4 — Touch persistence for `lastSeen`/`cwdSeen` (AUR-007)

- Persist touch updates with the existing serialized-snapshot discipline.
  Recommend **throttled persistence** (bounded interval / coalesced write) to
  avoid write amplification, reusing the current write/GC serialization.
  Immediate persistence on every touch rejected (unbounded writes); no
  persistence rejected (restart loss).
- **Mechanism CONFIRMED by the user 2026-11-27** (proposal Open question 3,
  option a: throttled/coalesced persistence); scenario requires
  restart-after-touch retention + snapshot consistency either way.

### D5 — No schema/protocol migration

Nothing in AUR-004/009/010/007 requires a runlog/session schema change or
bridge NDJSON field. `usedFallback` already exists in runlog and pipeline.

## Risks / Trade-offs

- **[AUR-004 contradicts observed simple behavior] →** explicitly scope to
  session preservation only; fallback-for-the-turn still uses a fresh session
  (PI SDK); verified by scenario tests. Invariant confirmed by user.
- **[Double-count partial text on retry] →** test: partial before death +
  retry continuation produces correct, non-duplicated final text.
- **[Nudge double-fire on restart] →** exactly-once: claim only after send;
  test concurrent + restart. 
- **[Touch-persistence write amplification] →** throttled/coalesced writes;
  snapshot serialization already bounds corruption; test concurrency.
- **[AUR-008 interaction] →** session recovery changes here do not decide TTL;
  user chose keep-current 168h TTL unchanged (AUR-008 not tasked).

## Migration Plan

1. AUR-009 + AUR-010 + AUR-007 first (confirmed findings; self-contained).
2. AUR-004 after explicit invariant confirmation (CONFIRMED 2026-11-27);
   fallback-preservation + adoption suppression behind scenario tests;
   pi-resilience stays satisfied.
3. Rollback is code-only; no data migration; no protocol change.
