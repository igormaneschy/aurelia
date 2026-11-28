# Tasks

Follow-up to `session-continuity-integrity` (v0.55.6). Confirmed findings first;
needs-decision items sit behind an explicit confirmation gate. No schema
migration; no bridge NDJSON protocol change.

## 0. Confirmation gate (blocking decisions)

- [x] 0.1 Confirm AUR-004 invariant (design D1): preserve the primary-provider
  session pointer across provider fallback; fallback message uses a fresh
  session for that turn only (PI SDK cross-provider limitation); next message
  returns to primary with checkpoint; suppress adoption of fallback-session
  `session_file`. Matches documented `.specs/features/pi-resilience`. —
  CONFIRMED by user 2026-11-27 (option a).
- [x] 0.2 Confirm AUR-007 mechanism (design D4): throttled/coalesced
  persistence of `lastSeen`/`cwdSeen` touches vs immediate persistence;
  scenario requires restart retention + snapshot consistency either way. —
  CONFIRMED by user 2026-11-27 (option a: throttled/coalesced persistence).
- [x] 0.3 (informational, no task) AUR-008 pointer TTL vs `session_file`
  validity: user chose option (a) keep current 168h TTL policy unchanged;
  NOT tasked, NOT implemented in this change.

## 1. Regression tests first (Go)

- [x] 1.1 AUR-009 test: process death mid-stream after partial assistant text
  — assert the partial is preserved (not lost), final output is not duplicated
  nor truncated. Files: `internal/pipeline/process_death_retry_test.go` —
  Verify: `go test ./internal/pipeline -run TestProcessDeathPreservesPartial -v`
  fails before the fix.
- [x] 1.2 AUR-009 test: retry run starts a fresh loop detector — no state leak
  from the dead run; loops in the retry are detected independently. Files:
  `internal/pipeline/process_death_retry_test.go` — Verify:
  `go test ./internal/pipeline -run TestProcessDeathRetryFreshLoopDetector -v`.
- [x] 1.3 AUR-010 test: `SendText` failure does not lose the one-shot nudge —
  claim is not consumed; nudge can be redelivered later. Files:
  `internal/pipeline/session_lifecycle_test.go` — Verify:
  `go test ./internal/pipeline -run TestNudgeNotLostOnSendFailure -v`.
- [x] 1.4 AUR-010 test: cold restart evaluates nudge eligibility at startup,
  not only on the next active turn with stats. Files:
  `internal/pipeline/session_lifecycle_test.go` — Verify:
  `go test ./internal/pipeline -run TestNudgeEvaluatedAtStartup -v`.
- [x] 1.5 AUR-007 test: touch (`lastSeen`/`cwdSeen`) without explicit write +
  restart retains state; snapshot stays consistent under read/write/GC
  concurrency. Files: `internal/session/*_test.go` — Verify:
  `go test ./internal/session -run 'TestTouchPersist|TestSnapshotConsistency' -v`.
- [x] 1.6 (after 0.1) AUR-004 test: fallback run does not overwrite the stored
  primary session pointer; fallback session not adopted; next message returns
  to primary with checkpoint; `session_resume_missing` still refuses fallback.
  Files: `internal/pipeline/query_execute_test.go`,
  `internal/pipeline/pipeline_test.go` — Verify:
  `go test ./internal/pipeline -run 'TestFallbackPreservesPrimary' -v`.

## 2. AUR-009 — process-death retry preserves partial + resets loop safety

- [x] 2.1 Carry `partialAssistant` accumulated before process death into the
  retry aggregation (append; no loss, no duplication of already-emitted text).
  Files: `internal/pipeline/process_death_retry.go`,
  `internal/pipeline/long_session_telemetry.go` — NOT changing checkpoint
  format. Verify: task 1.1 passes.
- [x] 2.2 Create a fresh `loopDetector` for the retry run instead of reusing
  the dead run's `loopDetect`; clear pending steering artifacts derived from
  the dead run. Files: `internal/pipeline/process_death_retry.go` — NOT
  changing `ProcessBridgeEvents` contract. Verify: task 1.2 passes.

## 3. AUR-010 — nudge claimed only after delivery; startup evaluation

- [x] 3.1 Reorder `maybeNudgeLongSession`: evaluate → `SendText` → claim
  `MarkLongSessionNudged` only on success; release the claim on send failure
  (add store release method, e.g. `ReleaseLongSessionNudge`); preserve
  exactly-once under concurrency. Files:
  `internal/pipeline/session_lifecycle.go`, `internal/session/store.go` — NOT
  changing nudge text/threshold. Verify: task 1.3 passes +
  `go test ./internal/session ./internal/pipeline -short`.
- [x] 3.2 Add startup evaluation: on daemon boot / cold-restart session
  restore, evaluate pending nudges once after the session store loads. Files:
  `internal/pipeline/session_lifecycle.go`, `cmd/aurelia/app.go` — NOT firing
  duplicates with the per-turn path. Verify: task 1.4 passes.

## 4. AUR-007 — touch persistence (after 0.2)

- [x] 4.1 Persist `lastSeen`/`cwdSeen` touch updates with the existing
  serialized-snapshot discipline; use throttled/coalesced writes if 0.2 picks
  throttled; keep snapshot consistency under concurrency. Files:
  `internal/session/store.go`, `internal/session/persistence.go` — NOT
  changing session schema. Verify: task 1.5 passes +
  `go test ./internal/session -short`.

## 5. AUR-004 — provider fallback preserves primary (after 0.1)

- [x] 5.1 Suppress adoption of fallback-session output so `handleSystemEvent`
  does not overwrite the stored primary session pointer; preserve pre-fallback
  pointer; next message returns to primary with checkpoint. `usedFallback`
  already exists. Files: `internal/pipeline/query_execute.go`,
  `internal/pipeline/pipeline.go`, `internal/pipeline/process_death_retry.go`
  — NOT clearing the transient fallback request (that is allowed);
  `session_resume_missing` still refuses fallback. Verify: task 1.6 passes +
  `go test ./internal/pipeline -short` + pi-resilience edge cases.

## 6. Integration and validation

- [x] 6.1 Run `go test ./... -short && go vet ./...`. Verify: green.
- [x] 6.2 `openspec validate session-recovery-consistency --strict --json` +
  `git diff --check`. Verify: valid.
- [ ] 6.3 Spec sync + archive after implementation and live validation, same
  flow as `session-continuity-integrity`. Verify: `openspec validate --specs`.
