# Design

## Context

See `proposal.md` for motivation and measured baseline. The repository is at `main` `b7f8426`. Current CI has four workflows: `ci.yml` (lint with Go 1.27.0 and golangci-lint v2.13.2, security with gosec + govulncheck, bridge-typecheck, test-build, tui-build matrix, desktop-rune), `gitleaks.yml` (job `scan`), `golangci-lint.yml` (job `golangci`) and `govulncheck.yml` (job `govulncheck`). The 11 required contexts are `lint`, `security`, `bridge-typecheck`, `test-build`, four `tui-build` shards, `golangci`, `govulncheck` and `scan`; `desktop-rune` is not required. Forking is disabled in the GitHub repository configuration (observed banner).

Relevant repository facts inspected for this design:

- Go module is `go 1.27`; bridge `embed.go` embeds `bundle.ts` (`//go:embed bundle.ts`); `Makefile` also copies `bundle.js` into `internal/bridge/bundle.js`.
- Bridge checks use Node 26, `npm ci`, `npm run typecheck`, `npm run build`, `npm test` and a bundle sync diff.
- Rune and IPC live under `desktop-rune/` and `desktop-rune/crates/aurelia-ipc/`; Go IPC lives under `internal/ipc/` and `internal/transport/`.
- Current TUI matrix uploads artifacts on every run; the new design uses four explicit TUI jobs and limits uploads to release/tag/manual.
- `.github/CODEOWNERS` names `@kocar` for `.github/`, but CODEOWNERS alone does not require or guarantee an approval. Existing GitHub review rules and `enforce_admins` must be inspected and preserved.
- `_rules/verify-ci-before-merge.md` currently requires ALL checks completed with success before merge. The proposed skip behavior conflicts with that rule and cannot advance without a separate explicit approval limited to non-required, selector-declared jobs; the rule itself is not modified by this change.
- Context7 was already consulted by the parent for pending path filters, `needs`/`always()` semantics and concurrency expressions; this design uses those conclusions without claiming unverified runtime behavior.

The migration must not create a window where branch protection waits for a check that no workflow emits, or where a stale/failed selector or an incomplete TUI observation lets an unsafe change merge. All remote GitHub changes are outside this planning turn and need explicit authorization.

## Goals / Non-Goals

**Goals:**

- Reduce runner work from duplicate lint/govulncheck and unnecessary jobs, while preserving equivalent or stronger coverage on impacted paths.
- Make impact selection conservative and fail closed through an always-executed `ci-required` aggregator using four individually observable explicit TUI target results.
- Keep fork PR execution read-only and secret-free even though forks are currently disabled.
- Preserve existing review rules and `enforce_admins`; require explicit human review of CI changes instead of relying on CODEOWNERS.
- Provide a staged, reversible migration from the 11 legacy contexts to `ci-required` + `scan` with unique `next-` identities, no deadlock, no bypass and explicit gates before skips, reactivation, protection changes and live evidence.
- Make contracts verifiable through structural tests, fixture-based scenarios and real-SHA evidence identified by workflow + name + SHA.

**Non-Goals:**

- No product code, protocol, deployment, release version, changelog or extra scope change.
- No promise of wall-time or monetary savings and no claim of even a minimum gain; removing the two duplicate dedicated jobs is a 71 s (~16.4% of runner) estimate with no measured wall-time gain and no history for `desktop-rune` on macOS.
- No reactivation of forks, no change to branch protection, review rules or `enforce_admins`, and no remote GitHub action during implementation without separate explicit authorization.
- No skip behavior enabled before explicit separate approval of the policy exception; no modification of `_rules/verify-ci-before-merge.md`.
- No new self-hosted runners, no `continue-on-error` gates, no coverage threshold policy change and no rewrite of Makefile deployment targets.
- No renumbering or reordering of roadmap items 6–9; this change is inserted as the next priority before AUR-108 only in the roadmap planning edit.

## Decisions

### 1. Final workflow topology, staging fifth workflow and triggers

Final state is exactly two workflows:

- `.github/workflows/ci.yml`: selector, quality gates, four explicit TUI jobs and `ci-required`.
- `.github/workflows/gitleaks.yml`: the single always-on `scan` job. No staging or final quality workflow defines another `scan`.

During migration only, add a temporary fifth workflow `.github/workflows/ci-next.yml` alongside the current four. It contains all new provisional jobs with ids **and visible names** prefixed `next-`, except the final aggregator job `ci-required`, which already uses its final id/visible name. Cleanup deletes `ci-next.yml` together with the old workflows, so no legacy check context coexists with an identically named provisional or final context.

Triggers for both final workflows and staging: `pull_request`, `push` to `main`, `push` of version tags (`v*`), `release` (`published`) and `workflow_dispatch`. Release/tag/manual always run full coverage; no workflow-level `paths`/`paths-ignore` filters are used, because a skipped workflow would leave required checks pending. Tag push and release publication can both fire for one release; non-PR runs are never cancelled, and this possible duplicate is documented rather than silently cancelled. `workflow_dispatch` has no skip/bypass input.

Permissions are least-privilege at workflow level: `contents: read` and, only where gitleaks needs PR metadata, `pull-requests: read`; no write permissions or repository secrets in PR paths. Artifact upload is allowed only for release/tag/manual and uses the GitHub runtime token, not repository secrets.

### 2. Consolidated gates, explicit TUI jobs and identity mapping

- **One lint**: job `lint` (staging `next-lint`) runs `golangci-lint` once using Go 1.27.0 and `golangci-lint v2.13.2` (preserving the export-data compatibility comment) or a later explicitly approved compatible pair. The dedicated `golangci` job/workflow is removed only in final cleanup.
- **One security gate**: job `security` (staging `next-security`) keeps `gosec -include=G401,G402,G404,G501,G502,G503,G504,G505,G506,G507,G601,G602 ./...` and runs one pinned `govulncheck` (no `@latest`, no duplicate dedicated workflow).
- **Go gate**: job `test-build` (staging `next-test-build`) keeps `go test -coverprofile=coverage.out ./...`, `go test -race ./internal/pipeline ./internal/telegram ./internal/bridge` (bridge included), coverage output and the trimmed build. No `continue-on-error`.
- **Bridge gate**: job `bridge-typecheck` (staging `next-bridge-typecheck`) keeps `npm ci`, `npm run typecheck`, `npm run build`, `npm test` and the bundle sync diff against `bridge/bundle.js` and `internal/bridge/bundle.js`.
- **Rune and IPC gate**: job `desktop-rune` (staging `next-desktop-rune`) keeps both Cargo test invocations; IPC crate tests are kept alongside Rune. Use the lockfile where present and record the exact commands. The job remains visible and conditional when `desktop-rune` is selected, but it is non-blocking and outside `ci-required`'s `needs`/profiles, matching the legacy where `desktop-rune` was never one of the 11 required contexts.
- **Explicit TUI jobs, no aggregate matrix**: replace the matrix with four explicit jobs sharing the common build script `.github/scripts/build_tui.sh` invoked with distinct `GOOS`/`GOARCH`. Each job has a distinct stable id and visible name, its own target pair, its own step execution and its own result observed individually in `ci-required`'s `needs`. There is no matrix aggregate result relied on as proof and no selector expectation JSON used as observation. Upload runs only on release/tag/manual.
- **Secret scan**: `gitleaks.yml` keeps job id/name `scan`, always executes with `fetch-depth: 0` and `GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}` (the automatic read-only token on fork PRs, not a repository secret), and does not depend on `ci-required`.

Identity mapping (id and visible `name:` are identical in each row; all staging provisional names have the `next-` prefix):

| Responsibility | Legacy during migration (untouched) | Staging `ci-next.yml` | Final `ci.yml` |
|---|---|---|---|
| Selector | — | `next-changes` | `changes` |
| Lint | `ci.yml` `lint` + `golangci` workflow | `next-lint` | `lint` |
| Security | `ci.yml` `security` + `govulncheck` workflow | `next-security` | `security` |
| Go tests/build | `ci.yml` `test-build` | `next-test-build` | `test-build` |
| Bridge | `ci.yml` `bridge-typecheck` | `next-bridge-typecheck` | `bridge-typecheck` |
| Rune/IPC (visível/condicional, não bloqueante) | `ci.yml` `desktop-rune` (não obrigatório) | `next-desktop-rune` | `desktop-rune` |
| TUI linux/amd64 | `ci.yml` `tui-build` matrix shard | `next-tui-linux-amd64` | `tui-linux-amd64` |
| TUI linux/arm64 | `ci.yml` `tui-build` matrix shard | `next-tui-linux-arm64` | `tui-linux-arm64` |
| TUI darwin/amd64 | `ci.yml` `tui-build` matrix shard | `next-tui-darwin-amd64` | `tui-darwin-amd64` |
| TUI darwin/arm64 | `ci.yml` `tui-build` matrix shard | `next-tui-darwin-arm64` | `tui-darwin-arm64` |
| Aggregator | — | `ci-required` | `ci-required` |
| Secret scan | `gitleaks.yml` `scan` | `gitleaks.yml` `scan` (único) | `gitleaks.yml` `scan` (único) |

Staging `ci-required` `needs` lists the exact staging blocking ids (`next-changes`, `next-lint`, `next-security`, `next-test-build`, `next-bridge-typecheck`, four `next-tui-*`) and excludes `next-desktop-rune`, which stays visible/conditional in the workflow but non-blocking. Final `ci-required` `needs` lists the final blocking ids (`changes`, `lint`, `security`, `test-build`, `bridge-typecheck`, four `tui-*`) and excludes `desktop-rune`, preserving the legacy non-required Rune/IPC job. `ci-required` keeps its id/name across the transition. Structural tests assert this mapping, prefix rules, uniqueness of all job ids and visible names across active workflows, and absence of collisions. Cleanup replaces `ci.yml`, deletes `ci-next.yml` and the two dedicated workflows in one step; because legacy jobs disappear in the same change and staging names disappear with `ci-next.yml`, final ids cannot collide with legacy or staging contexts.

### 3. Tool pins and cache review

- Pin all actions to immutable full commit SHAs with a readable version comment; pin toolchains and installed tools to exact versions (no `latest`, `stable` or floating major/minor). Lint keeps Go 1.27.0 for golangci-lint 2.13.x compatibility; other Go jobs use an explicit patch verified locally, and any intentional difference is documented. Node, Rust, gosec and govulncheck versions are explicit values verified during implementation.
- Review every cache: keys include OS, tool version and the corresponding lock hash (`go.sum`, `bridge/package-lock.json`, `Cargo.lock`); restore keys do not cross ecosystems. Go jobs may cache `~/go/pkg/mod` plus the compiler build cache `~/.cache/go-build` under keys scoped by OS, exact Go version and `go.sum` hash; caches must never include repository scripts, secrets, Rust targets/artifacts (`desktop-rune/target`), `dist/`, `node_modules` or uploaded artifacts. Fork PR caches remain read-only/isolated per GitHub's cache rules.

### 4. Conservative impact selection

A single owner, `.github/scripts/ci_scope.py` (Python 3 standard library, deterministic, no network/secrets), runs in the always-first selector job (`next-changes` in staging, `changes` final). It emits a versioned JSON contract with `mode` and the logical selected set (for example `lint`, `security`, `test-build`, `bridge-typecheck`, `desktop-rune`, `tui` boolean) plus diagnostic reasons. It does not emit a TUI matrix expectation used as an observation; selection only declares whether the four explicit TUI jobs should run. Release/tag/manual short-circuit to `mode: full`.

For PR and `push` to `main`, the selector compares base and head SHAs using `git diff --name-status --no-renames -z`, so a rename contributes both the deleted old path and the added new path. Deletions contribute the deleted path. It fetches only the required base object read-only. The following buckets are conservative:

| Bucket / input | Paths (examples; exact allowlist lives in the selector and tests) | Jobs affected |
|---|---|---|
| Docs-only | Explicit allowlist under `docs/`, `.specs/`, `openspec/`, `notes/` and root Markdown docs; never `.github/` | Only `ci-required` in `ci.yml`; `scan` still always runs |
| Shared dependencies | `go.mod`, `go.sum`, `bridge/package.json`, `bridge/package-lock.json`, `desktop-rune/Cargo.toml`, `desktop-rune/Cargo.lock`, `desktop-rune/crates/aurelia-ipc/Cargo.toml` | Go module inputs select `lint`, `security`, `test-build` and the four TUI jobs; bridge package manifests/lock select `bridge-typecheck`; IPC/Cargo manifests select Go `test-build` and `desktop-rune` |
| Go build inputs | `**/*.go`, `go.mod`, `go.sum`, `cmd/**`, `internal/**`, `pkg/**`, `e2e/**` | `lint`, `security`, `test-build` and the four TUI jobs |
| Bridge inputs | `bridge/**`, `bridge/package*.json`, `internal/bridge/bundle.ts`, `internal/bridge/bundle.js` | `bridge-typecheck`; embedded bundle files also select Go jobs |
| IPC inputs | `internal/ipc/**`, `internal/transport/**`, `desktop-rune/crates/aurelia-ipc/**`, `desktop-rune/Cargo.toml`, `desktop-rune/crates/aurelia-ipc/Cargo.toml`, `desktop-rune/Cargo.lock` | Go `test-build` and `desktop-rune`; Go IPC paths also select Go jobs through the Go bucket; every IPC Rust file and Cargo manifest always selects both Go `test-build` and `desktop-rune` |
| Rune inputs | `desktop-rune/**` excluding build output | `desktop-rune` (plus IPC/Cargo manifests also select Go `test-build`) |
| TUI inputs | Any Go/build input plus `cmd/aurelia-tui/**`, `internal/tui/**`, `internal/tuisessions/**` | Four explicit TUI jobs (conservative: shared Go packages may affect TUI) |
| Own CI / build tooling | `.github/**`, `Makefile`, `scripts/**` | `full`: every job and all four explicit TUI jobs |
| Unknown path | Any path outside the explicit buckets or an unparsable status | `full` |

Failure/conservatism rules: failed fetch/diff, missing merge base, zero/unknown base SHA on push, shallow/incomplete diff, non-UTF8 or unknown status, empty diff when a base/head pair was expected, or unknown path -> `mode: full`, never skip. Mixed docs+code takes the union of code buckets. Only a selector crash or malformed output fails the selector job; `ci-required` then fails closed. A partial or duplicate TUI target set cannot be requested through selector JSON: the four jobs are static and structural tests enforce unique id, visible name, target pair and common build script; `ci-required` checks each of the four individual results.

### 5. Fail-closed `ci-required` aggregator

Add job `ci-required` in staging and final workflows, with `if: always()`, depending on the blocking jobs of its profile: selector, blocking profile jobs and the four explicit TUI jobs. The visible conditional `next-desktop-rune`/`desktop-rune` job is outside `needs` and both profiles, so the aggregator does not observe it and macOS runner cancellation/unavailability cannot fail it. Its logic is owned by `.github/scripts/ci_required.py` (pure Python standard library, no network/secrets, tested by fixtures). The script has explicit `next` (staging) and `final` profiles mapping logical selection keys to exact workflow job ids while keeping `desktop-rune` as a valid selector key only; structural tests assert that each workflow's `needs` list matches its profile and job mapping. It never runs untrusted build code and has read-only permissions.

Approval requires all of the following:

1. Selector job succeeded and emitted valid versioned JSON with a known mode and allowed logical keys; otherwise fail.
2. Every expected job has `result == success`; an expected `skipped`, `failure` or `cancelled` fails.
3. Any blocking job in the profile with `failure` or `cancelled` fails even if not expected; a non-expected job must be `skipped` or `success` (over-execution is not penalized, under-execution is).
4. When TUI is expected, `needs` provides all four individual TUI results, each `success`; any absent, duplicate or non-success result fails. When TUI is not expected, all four must be `skipped`. The aggregator does not accept a selector expectation JSON or a single aggregate matrix result as proof.
5. Missing/unknown needs entries, unexpected result keys, selector failure or malformed JSON fail closed.

The aggregator is the only required status from `ci.yml` after migration; `scan` remains a separate required check in `gitleaks.yml`.

### 6. Concurrency, fork safety and untrusted checkout

- Concurrency is workflow-level. On `pull_request`, group by workflow and PR number with `cancel-in-progress: true`. On all other events, group by workflow and `github.run_id` with `cancel-in-progress: false`, so main pushes, tags, releases and manual runs are never cancelled by a newer run.
- Use `pull_request` only; never `pull_request_target`. No repository secrets are referenced in PR jobs; `GITHUB_TOKEN` is read-only. No step gets write permissions or elevation on PR paths; no self-hosted runners.
- Checkout uses a pinned action SHA and `persist-credentials: false`; fetch base/head objects as needed with read-only access. Never run PR code with a write token. `ci_scope.py`, `ci_required.py` and `build_tui.sh` are deterministic and contain no secrets/network; PRs changing any `.github/**` path force `full` and still require the protected checks plus explicit human review.
- Forking is currently disabled; the design only prepares safe behavior if it is reactivated. Reactivating forks is a separate remote authorization gate (Gate R) that must be explicit before any live evidence and is not part of this change.
- `gitleaks` requires `GITHUB_TOKEN` env (known gotcha); on fork PRs this is the automatic read-only token. If the action attempts comments/annotations, it must not be given write permissions; the check result remains the exit status.
- `scan` exists only in `gitleaks.yml`; staging and final quality workflows define no `scan` job.

### 7. Human review and preservation of protection settings

CODEOWNERS does not guarantee an approval. Before any migration step or live evidence, inspect and record the actual GitHub protection/ruleset settings: required status checks, `required_pull_request_reviews` (approving review count, `require_code_owner_reviews`, dismiss-stale and last-push approval flags), `enforce_admins`, restrictions/rulesets and fork status. The migration cannot rely on CODEOWNERS alone:

- Every PR changing `.github/**` or the CI scripts (`ci_scope.py`, `ci_required.py`, `build_tui.sh`) requires explicit human maintainer review approval recorded before merge. If existing protection rules do not enforce review, do not change them without separate authorization; the explicit human approval remains an operational gate and its absence blocks merge.
- Existing review rules and `enforce_admins` are preserved unchanged across the protection switch. Any change to review rules, `enforce_admins`, restrictions or forks requires separate explicit authorization, never bundled with this migration.
- Rollback verifies and restores protection settings, review rules and `enforce_admins` alongside required checks, and records the before/after evidence.

### 8. Owners, dependency direction and structural tests

| Responsibility | Owner / location | Callers and dependencies | Invariants and tests |
|---|---|---|---|
| Workflow topology, triggers, permissions, concurrency, pins | `.github/workflows/ci.yml`, `.github/workflows/gitleaks.yml`; temporary `.github/workflows/ci-next.yml` | Invoked by GitHub; calls scripts below | Structural tests assert final two workflows, staging fifth temporary, `next-` id+visible-name prefix except `ci-required`, unique ids/names across active workflows, single `scan` in gitleaks, triggers, permissions, concurrency, pins, uploads, fork safety and no `continue-on-error` |
| Impact selection | `.github/scripts/ci_scope.py` | Only selector job (`next-changes` or `changes`); stdlib only, no imports from app code | Deterministic fixture tests: docs-only, Go, bridge, IPC both sides including IPC Rust/Cargo manifests always Go `test-build` + `desktop-rune`, embedded bundle, rename/delete, unknown/incomplete, own CI full, release/tag/manual full; output schema validation; no TUI expectation observation |
| Fail-closed aggregation | `.github/scripts/ci_required.py` | Only `ci-required` job; receives `needs` results and selector JSON | Fixture tests for `next` and `final` profiles: success, selector failure/malformed JSON, expected skip/failure/cancel, unexpected failure/cancel, four individual TUI results success, missing/duplicate/3-of-4 TUI result failure, docs-only skip; only read-only inputs |
| Common TUI build logic | `.github/scripts/build_tui.sh` | Invoked by the four explicit TUI jobs with distinct GOOS/GOARCH | Structural tests assert all four jobs use this script with unique target pairs and artifact naming; `bash -n` check |
| Structural and fixture tests | `internal/ciworkflow` (Go tests; stdlib + existing `gopkg.in/yaml.v3`) | Depends on workflow/script files; not imported by runtime packages | `go test ./internal/ciworkflow`; parses YAML/expressions, asserts absence/duplication of TUI targets/jobs, unique contexts, staging mapping and invokes pure scripts with fixtures |
| Documentation and local parity | `docs/OPERATIONS.md`, `.specs/codebase/STACK.md`, `STRUCTURE.md`, `TESTING.md`, `desktop-rune/README.md`, `Makefile` race target | No runtime dependency | Reflect final pins, workflow names, race package list and validation commands; no new version placeholders in edited docs; pre-existing placeholders in unrelated docs are out of scope |
| Protection, review rules, `enforce_admins` and forks | GitHub repository settings (external, authorized operator) | Not repository code | Gate H verifies/preserves before/after/rollback; Gate R for reactivation before live evidence; separate authorization, evidence, rollback; no bypass |
| Merge policy rule | `_rules/verify-ci-before-merge.md` in ai-memory | Read-only for this change | Gate S records conflict and blocks skips until explicit separate approval; rule not edited |

Dependency direction is one-way: workflows -> scripts; tests -> workflows/scripts; application code does not import CI tooling. The aggregator validates only results/JSON; it never judges path impact itself, avoiding duplicated policy.

### 9. Gates and migration without gaps or deadlock

The migration is gated and must stop at each gate:

- **Gate S — skip policy conflict (blocking before implementation/skips)**: record that `_rules/verify-ci-before-merge.md` requires ALL checks green. No staging implementation, skip behavior or migration advance starts until explicit separate user approval of an exception limited to non-required jobs declared by the selector. Required and legacy checks are never skipped and must be green. The existing rule is not modified now or by this change.
- **Gate R — reactivation before live evidence**: fork remains disabled; any reactivation of fork or paused workflow/rule requires explicit separate authorization recorded **before** any live evidence that depends on it. No reactivation occurs during this migration; live evidence uses only PRs in this repository. If the gate is not authorized, fork stays disabled and no fork live evidence is collected.
- **Gate H — review and protection baseline**: verify and record required review rules, code-owner review flag, `enforce_admins`, required checks, restrictions/rulesets and fork status before any evidence/remote change; require explicit human review of every CI-change PR; preserve these settings through switch and rollback; no rule changes without authorization.
- **Gate A — protection switch authorization**: separate explicit user authorization after real-SHA evidence; changes required checks to `ci-required` + `scan` while preserving review rules and `enforce_admins`, never disabling protection and never enabling bypass.

Migration sequence:

1. Complete Gates S, R and H records/approvals; if Gate S is not approved, stop before any implementation.
2. **Stage 1 additive**: keep legacy `ci.yml` jobs, `golangci-lint.yml` and `govulncheck.yml` untouched and emitted; apply gitleaks hardening while preserving the unique `scan` job. Add fifth workflow `ci-next.yml` with all provisional ids and visible names `next-*` except `ci-required`, triggers as in Decision 1. Add scripts/tests. Open a real PR (with explicit human review of CI changes), verify on real SHA(s) that all 11 legacy checks still run and `ci-required` + staging jobs run with equivalent coverage; no context collision. Verify TUI has four individual `next-tui-*` checks. Record results keyed by workflow + name + SHA, job/runner counts, wall time and critical path against the 27/11 baseline; state no wall/monetary or minimum gain claim and note no Rune macOS history. Temporary duplicate cost is accepted for this verification window.
3. **Gate A and protection switch**: only after evidence and separate authorization, change required contexts to `ci-required` + `scan`, preserving review rules and `enforce_admins`, no bypass. Verify on a new real PR SHA that required checks are exactly those two, green and mergeable, review rules/enforce_admins unchanged, and legacy checks remain emitted non-required. On failure restore the previous 11 contexts (legacy workflows still present) and verify review settings; no cleanup yet.
4. **Stage 2 cleanup**: with explicit human review, replace `ci.yml` with the optimized final workflow (final ids from the mapping, `ci-required` id/name preserved, `needs` updated to final profile), delete `ci-next.yml`, `golangci-lint.yml` and `govulncheck.yml`, update docs/tests. Because legacy jobs and staging names leave in the same transition, there is no context collision; `scan` remains unique in gitleaks. Verify cleanup PR and post-merge real PR/main run.
5. **Rollback**: before Gate A, remove staging workflow; after Gate A before cleanup, restore previous protection to 11 legacy contexts and preserve review rules/enforce_admins (legacy workflows still emitted) and remove staging; after cleanup, revert the cleanup commit (restoring legacy workflows/jobs while `ci-required`+`scan` continue to be emitted by the restored staging/final workflow as applicable), then restore previous protection, review rules and `enforce_admins` with separate authorization and verify. No bypass or force-merge at any step.
6. **Separate reactivation authorization**: after rollback/migration, reactivating forks (currently disabled) or any paused workflow/rule remains a separate explicit gate, not embedded in this migration; fork PR safety must be validated/static as part of that future gate.

### 10. Validation scenarios and evidence

Structural tests must cover: final exactly two workflows; staging fifth workflow temporary; every staging provisional job has id **and** visible name `next-*` except `ci-required`; id/visible-name uniqueness across active workflows; `ci-required` needs matches staging/final profile mapping; single `scan` only in `gitleaks.yml`; no dedicated golangci/govulncheck workflows after cleanup; no workflow-level paths filters; triggers including release/tag/manual; workflow-level read-only permissions and no `pull_request_target`; pinned actions/tools and cache key conventions, including Go module and `~/.cache/go-build` caches; PR-only cancellation expression; one lint/one govulncheck with gosec; Go coverage/build/race including `internal/bridge`; bridge typecheck/build/test/sync; Rune and IPC commands; exactly four explicit TUI jobs with unique ids, visible names and target pairs, all using `.github/scripts/build_tui.sh`, no matrix aggregate result, conditional skip and upload only release/tag/manual; absence/duplication of a TUI target fails structural tests; `ci-required` has `always()`, all four TUI ids in `needs`, and `needs` excludes the non-blocking `next-desktop-rune`/`desktop-rune`; `scan` always-on with token/fetch-depth; no `continue-on-error`.

Fixture scenarios for scripts: docs-only selects no code jobs; Go selects lint/security/test-build/four TUI; bridge selects bridge and embedded sync; IPC Go/Rust and Cargo manifests select both sides with IPC Rust/manifests always Go `test-build` + `desktop-rune`; bundle changes select Go + bridge; rename/delete use both paths; unknown/incomplete diff forces full; own CI forces full; release/tag/manual forces full; selector failure/malformed output fails aggregator; expected skip/failure/cancel fails; unexpected failure/cancel fails; four individual TUI results success passes; missing/duplicate/3-of-4 TUI result fails; non-blocking Rune unavailable/cancelled outside needs does not fail the aggregator; selector JSON carrying only logical selection is not treated as observation of targets; docs-only skip passes according to approved policy.

Real validation before promotion requires actual PR SHA evidence (not a simulated local result): records from `gh pr view --json statusCheckRollup` or check-runs with workflow + name + SHA mapping, distinguishing staging `next-*` from legacy checks at the same SHA, all legacy and new results, observed job/runner/wall metrics versus the 27/11 baseline, review approval and preserved review rules/enforce_admins, and explicit note when wall time did not improve or no minimum gain can be claimed. Local checks: `python3 -m py_compile` scripts, `bash -n .github/scripts/build_tui.sh`, `go test ./internal/ciworkflow`, `go test ./... -short`, `go vet ./...`, YAML structural tests, `git diff --check`, and `openspec validate ci-workflow-optimization --strict`. Do not claim savings beyond measured runner reduction (71 s / ~16.4% estimate only for removing dedicated lint/govulncheck jobs; no claim for macOS Rune).

## Risks / Trade-offs

- [Critical path unchanged] `test-build` is critical in 5/5 measured pushes; conditional/removal changes reduce runner work but may not reduce wall time. -> Record measured results, state no wall-time guarantee and no minimum gain; make no monetary claims.
- [Merge-rule conflict] Current `_rules/verify-ci-before-merge.md` requires all checks green and conflicts with skipping non-required jobs. -> Gate S blocks migration until explicit separate approval of the restricted skip exception; required/legacy checks never skip; do not modify the rule.
- [CODEOWNERS is not enforcement] CODEOWNERS presence does not guarantee approval. -> Gate H verifies and preserves review rules/enforce_admins before/after/rollback; explicit human review required for every CI PR; no rule changes without authorization.
- [Aggregate matrix gives false proof] A single matrix job result cannot prove all four TUI targets ran. -> Four explicit jobs with distinct ids/names/targets, common build script, four individual `needs` results, absence/duplication structural tests and per-target aggregator fixtures.
- [Context collision during migration] Staging jobs could shadow legacy checks. -> All provisional ids and visible names prefixed `next-` except `ci-required`; unique ids/names tests; evidence by workflow + name + SHA; cleanup removes legacy/staging in one transition; `scan` single in gitleaks.
- [Missing a dependency edge in selection] A path could affect an unselected job. -> Conservative buckets (all Go inputs select four TUI jobs, IPC Rust/Cargo manifests always select Go test-build + Rune, embedded files select Go + bridge), unknown/incomplete diff and own CI force full; fixture tests cover each bucket.
- [Fail-open selector or malformed output] A broken selector could skip required work. -> `ci-required` always executes, rejects invalid JSON/missing/duplicate TUI results/expected skips and fails on failures/cancellations; scripts are pure and fixture-tested.
- [Deadlock or settings loss during migration] Removing workflows or changing protection could leave required checks pending or drop review rules. -> Staged `ci-next.yml`, 11 legacy contexts untouched until new checks verified on real SHA, Gate A protection switch authorized separately, Gate H/C review rules verified and preserved, cleanup only after post-switch verification, documented rollback.
- [Fork/untrusted PR exposure] Workflows execute PR code. -> `pull_request` only, read-only least permissions, no repository secrets, `persist-credentials: false`, pinned action SHAs; Gate R explicit before live evidence; fork reactivation separately authorized; residual workflow-modification risk mitigated by own-CI full runs and explicit human review.
- [Cache poisoning or stale builds] Shared caches can cross jobs/branches. -> Lock-hash/tool-version keys; Go jobs may cache dependency modules plus the `~/.cache/go-build` compiler cache scoped by OS/Go version/`go.sum`, while Rust targets, `dist/`, `node_modules`, scripts, secrets and uploaded artifacts stay forbidden; rely on `npm ci`, Cargo lock and Go checksums; review cache keys in structural checks.
- [Temporary duplicate CI cost] Staging runs old and new jobs concurrently as a fifth workflow. -> Time-boxed verification window; remove staging/legacy only after evidence and protection checks; record runner impact.
- [Action/tool version drift] Different Go/lint pins caused past failures. -> Single lint pin pair preserved, no `latest`, explicit tool versions and documented compatibility exceptions; gotcha checks in tasks.
- [Documentation drift] Edits could introduce stale claims or new placeholders. -> Update docs only with verified final commands/pins and no new future-version placeholders; pre-existing placeholders in unrelated docs are out of scope.
