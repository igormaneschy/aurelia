## Why

After `session-continuity-integrity` (v0.55.6) removed the wrong-state continuity
defects, several recovery-path inconsistencies remain inside the turn-recovery
machinery. Recovery should never silently continue from state the user did not
ask for, and a turn that is retried should not lose already-emitted output or
safety bookkeeping. The findings (`.specs/project/REVIEW_2026_11.md`, workstream
`session-recovery-consistency`, roadmap step 2):

- **AUR-004** (`needs-decision`, severity high): when a provider error triggers
  the OpenRouter fallback, `tryQueryFallback` clears `Resume`/`Continue` on the
  fallback request (`internal/pipeline/query_execute.go`) and the Go layer adopts
  whatever `session_file` the fallback run emits (`handleSystemEvent`), so the
  user's primary session pointer is silently replaced by a fallback session.
  The `pi-resilience` spec (`.specs/features/pi-resilience/spec.md` edge cases)
  already says the primary-provider session **is preserved**, the fallback
  message starts a new session for that turn (PI SDK sessions are not portable
  across providers), and the next message returns to the primary provider. The
  **recorded recommendation** is to make the code match the documented
  invariant: preserve the primary pointer and return with checkpoint; only a
  decision plus design review remains.
- **AUR-009** (confirmed, medium): the process-death retry
  (`internal/pipeline/process_death_retry.go`) does not preserve
  `partialAssistant` text already streamed before the bridge died, and does not
  restart/reset the loop detector for the retry run — partial output is lost and
  loop safety state leaks across runs.
- **AUR-010** (confirmed, low): the long-session nudge is claimed *before*
  `SendText` (`internal/session/store.go`, `internal/pipeline/session_lifecycle.go`);
  if delivery fails the one-shot nudge is silently lost, and after a cold
  restart the nudge is only evaluated on the next active turn with stats, not at
  startup.
- **AUR-007** (confirmed, low): `lastSeen`/`cwdSeen` are updated on reads
  without immediate persistence; the window is bounded by the fact that
  writes/GC serialize the snapshot, but a restart after a touch can lose it.
- **AUR-008** (`needs-decision`, medium): the 168h session pointer TTL can drop
  a cold session's pointer while the underlying PI `session_file` is still
  valid. Product decision pending; not tasked here.

## What Changes

- **AUR-004 — preserve primary session across provider fallback** (contingent on
  confirming the invariant in design review): fallback requests must not clear
  the primary `Resume`/`Continue`; the stored primary session pointer must not
  be overwritten by a fallback-session adoption; return to primary with
  checkpoint on the next message. Explicitly distinct from the
  `session_resume_missing` path shipped in v0.55.6 (which already refuses
  OpenRouter fallback). No behavior change for non-`opts.resume` session
  creation or `/new`.
- **AUR-009 — process-death retry preserves partial output and resets
  loop safety**: the retry accumulates/keeps `partialAssistant` text already
  streamed before process death and starts a fresh loop detector for the new
  run; no text is lost and loops in the retry run are detected independently.
- **AUR-010 — nudge claimed only after delivery; startup evaluation**: claim
  the one-shot nudge only after `SendText` succeeds (release the claim on
  failure); evaluate nudge eligibility at startup/cold-restart, not only on the
  next active turn with stats.
- **AUR-007 — persist touch state**: `lastSeen`/`cwdSeen` updates are persisted
  (recommended: throttled persistence to keep write volume bounded, pending
  confirmation) so a restart does not lose them; restart-after-touch covered by
  test.
- **No schema migration, no protocol change.**

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `pi-sdk-bridge`: provider-fallback preserves the primary session pointer and
  returns with checkpoint (AUR-004); process-death retry preserves partial
  output and restarts loop detection (AUR-009).
- `long-session-ux`: one-shot nudge claimed only after delivery and evaluated
  at startup (AUR-010); session touch persistence (AUR-007).

## Impact

- Go: `internal/pipeline/query_execute.go` (`tryQueryFallback` no longer clears
  resume for the primary; adoption guard in `handleSystemEvent`/caller),
  `internal/pipeline/pipeline.go`, `internal/pipeline/process_death_retry.go`,
  `internal/pipeline/long_session_telemetry.go`,
  `internal/session/store.go`, `internal/session/persistence.go`,
  `internal/pipeline/session_lifecycle.go`, `cmd/aurelia/app.go`,
  `internal/pipeline/prompt_builder.go`.
- Specs: `openspec/specs/pi-sdk-bridge`, `openspec/specs/long-session-ux`
  (delta); note existing documented invariant in `.specs/features/pi-resilience`.
- Compatibility: no data migration; fallback still uses a fresh session *for
  that turn only* (PI SDK cross-provider limitation); no protocol change.

## Open questions

1. **AUR-004 invariant confirmation (blocking):** confirm preserve-primary +
   return-with-checkpoint (matches pi-resilience) vs any variant. No tasks for
   AUR-004 until confirmed. — RESOLVED 2026-11-27 by user (confirm
   preserve-primary, option a).
2. **AUR-008 (blocking, product decision):** pointer TTL 168h vs PI
   `session_file` validity. Proposed fallback: expire by TTL but validate
   `session_file` existence on resume; not tasked until decided. — RESOLVED
   2026-11-27 by user (option a: keep current 168h TTL unchanged); still
   not tasked.
3. **AUR-007 mechanism:** immediate persistence vs throttled persistence for
   touch updates (recommend throttled, e.g. bounded interval, reusing the
   existing serialized-snapshot discipline). — RESOLVED 2026-11-27 by user
   (option a: throttled/coalesced persistence).

## Out of scope

- `session-continuity-integrity` (shipped v0.55.6: AUR-001/002/003).
- `context-observability-hardening` (AUR-005/006/045/046).
- `runtime-cron-hardening` (AUR-024–041, roadmap step 2 alternative by risk).
- `desktop-session-parity`, `cross-surface-work-continuity`.
- Fallback provider selection/model behavior and error classification itself.
