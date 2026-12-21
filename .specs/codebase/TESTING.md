# Testing Infrastructure

## Test Frameworks

**Unit/Integration:** Standard Go `testing` package
**E2E:** Standard `testing` with bridge helpers
**Assertions:** Direct `if` comparisons + `t.Fatalf()` — no testify
**Coverage:** Not configured (no explicit targets or enforcement)

## Test Organization

**Location:** Co-located with source files (`*_test.go` in same package)
**Naming:** `{source_file}_test.go` (e.g., `scheduler.go` → `scheduler_test.go`)
**E2E:** Separate `e2e/` directory at project root

**Package distribution:**
- `cmd/aurelia/` — 1 test file (onboarding)
- `internal/agents/` — 2 test files (registry, SDK)
- `internal/bridge/` — 1 test file
- `internal/config/` — 1 test file
- `internal/cron/` — 5 test files (scheduler, service, store, delivery, runtime)
- `internal/persona/` — 3 test files (canonical, loader, optional file)
- `internal/runtime/` — 2 test files (bootstrap, resolver)
- `internal/session/` — 2 test files (store, tracker)
- `internal/telegram/` — 8 test files (activity, bootstrap, cron handlers, input pipeline, input, markdown, output, send)
- `pkg/stt/` — 1 test file
- `e2e/` — 2 test files

## Testing Patterns

### Unit Tests

**Approach:** Test public behavior via direct function calls. Use hand-written fakes for dependencies.

**Fake pattern example:**
```go
type fakeCronStore struct {
    jobs       []CronJob
    executions []CronExecution
    createErr  error
}
func (f *fakeCronStore) CreateJob(ctx context.Context, job CronJob) error {
    if f.createErr != nil { return f.createErr }
    f.jobs = append(f.jobs, job)
    return nil
}
```

**Test naming:** `Test{Function}_{Scenario}` or `Test{Function}_{Behavior}`
```go
func TestRunOnboard_SavesInteractiveConfig(t *testing.T) { ... }
func TestScheduler_RunDueJobs_ExecutesAndRecords(t *testing.T) { ... }
func TestClassifyPrompt_ContainsAgentNames(t *testing.T) { ... }
```

**Setup pattern:** `t.TempDir()` + `t.Setenv()` for isolated file system tests
```go
tmpDir := t.TempDir()
t.Setenv("AURELIA_HOME", tmpDir)
```

### Integration Tests

**Approach:** Wire real components together (e.g., SQLite store with scheduler). No external service mocking.

### E2E Tests

**Location:** `e2e/e2e_test.go`, `e2e/bridge_helper_test.go`
**Approach:** Test full wiring — bootstrap, routing, scheduling, bridge protocol
**Helper:** Bridge protocol test helpers for NDJSON communication

## Test Execution

**Commands:**
```bash
go test ./...                    # All tests
go test ./internal/cron/...      # Package-specific
go test -run TestScheduler ./... # Specific test
```

**CI:** GitHub Actions on `ubuntu-latest` and `macos-latest` (`.github/workflows/ci.yml` and `.github/workflows/gitleaks.yml`)
- `.github/workflows/ci.yml`: impact selector `changes`, single `lint` (Go 1.27.0, golangci-lint v2.13.2), single `security` (gosec v2.30.0 + govulncheck v1.11.0), `test-build` (coverage, `go test -race` including `./internal/bridge`, build), `bridge-typecheck` (Node 26.14.0), conditional non-blocking `desktop-rune` on `macos-latest` (Rust 1.100.1) restricted to distribution events (release, workflow_dispatch, `refs/tags/v*` pushes; never on PRs or branch pushes), four explicit TUI jobs (`tui-linux-amd64`, `tui-linux-arm64`, `tui-darwin-amd64`, `tui-darwin-arm64`) with uploads only on release/tag/manual, and fail-closed `ci-required` (`final` profile)
- `.github/workflows/gitleaks.yml`: single always-on `scan` secret scan
- Caching: `~/.cache/go-build` + `~/go/pkg/mod` for Go jobs; lock-hash keys reviewed per toolchain
- Local validation: `go test ./... -short -count=1`, `go test ./internal/ciworkflow -count=1`, `make race` (`./internal/pipeline ./internal/telegram ./internal/bridge`), `go vet ./...`

## Patterns & Observations

- **No external mocking framework** — all fakes are hand-written structs implementing interfaces
- **No assertion library** — uses `if val != expected { t.Fatalf(...) }` pattern
- **Subtests:** Used occasionally with `t.Run()` but not the primary pattern
- **Table-driven tests:** Not widely adopted — most tests are individual functions
- **Parallel tests:** Not explicitly used (`t.Parallel()` not observed)
- **Build tags:** None for test separation
