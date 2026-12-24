## 0. Step 1 corrections (planning)

- [x] 0.1 Allow the exact `telegram react` shape in stage 1 (design D5).
- [x] 0.2 Verification uses `npm test` in `bridge/`; new test files are registered in `bridge/package.json`.
- [x] 0.3 Audit `program` is a fixed list or `other`; `input_digest` dropped (design D4).
- [x] 0.4 Stage 2 requires an allowlist review recorded from the audit (task 4.5 precondition).

## 1. Normalization and classification (lane A: bridge tool names)

- [ ] 1.1 Create `bridge/tool-policy-map.ts` (create): map every SDK and extension name, both spellings, to a policy class; `memory_` prefix class; anything else `unlisted`. Done: `classOf("read")` and `classOf("Read")` return `path`; `classOf("find")` returns `path`; `classOf("fetch_content")` returns `url`; `classOf("memory_query")` returns `memory`. Verify: `cd bridge && npm test` (file registered in `package.json`). Reqs: spec "Every exposed tool name has one policy class".
- [ ] 1.2 Edit `translateToolName` (`bridge/index.ts`) to read the same table. Done: `translateAllowedTools` output for fixed inputs equals the golden fixture captured before any code change (task 2.0). Verify: `npm test`. Invariant: allowlist output feeds the fingerprint.
- [ ] 1.3 Edit `evaluateToolPolicy` (`bridge/index.ts`) to switch on the class instead of the capitalized names. Done: the existing capitalized cases pass unchanged, and lowercase SDK names are judged the same way. Verify: `npm test`. Reqs: spec "SDK lowercase name is judged like its configured name".
- [ ] 1.4 Create `bridge/tool-policy-registry.test.ts` (create): run the real SDK tool definitions from `createCodingTools` and the extension names from `bridge/testdata/extension-tools.json`, and assert each name has a class. Done: the test fails when an entry is removed from the table (checked once, not committed). Verify: `npm test`. Reqs: spec "New tool without an entry fails the registry test".
- [ ] 1.5 Edit `internal/security/extension_tools_test.go` and add `bridge/testdata/extension-tools.json` (create): the Go test asserts that `ProfileExtensionTools` output equals the fixture; task 1.4 reads the same fixture. Done: changing one side alone fails a test. Verify: `go test ./internal/security/ -run ExtensionTools` and `cd bridge && npm test`.

## 2. Hard and soft rules, stage flag, gap fixes (lane B: policy and Go wiring)

- [ ] 2.0 Capture golden values before any code change: `translateAllowedTools` output for the fixed profiles, and the approval fingerprint of one fixed request (`internal/cron/approval_request_test.go`). Done: values recorded in the test files. Verify: `npm test` and `go test ./internal/cron/ -run ApprovalRequestFingerprint` pass on the unchanged tree. Reqs: spec "Policy changes keep approvals and grants intact".
- [ ] 2.1 Create `bridge/tool-policy-stage.ts` (create): owns the record and enforce decision for soft rules. Hard rules never call it. Done: in the record stage a soft violation returns `allow` with decision `would_block`; in the enforce stage it returns `block`. Verify: `npm test` (cases in `bridge/tool-policy-stage.test.ts`, create). Reqs: spec "Soft rules are recorded before they are enforced".
- [ ] 2.2 Edit `bridge/index.ts` (`evaluateToolPolicy` Bash case and `evaluatePathTool`): hard rules block regardless of `mode`; the `refuse()` path for sensitive reads stops allowing in warn mode. A path that is both sensitive and outside cwd is hard. Done: `read` of `.env` is blocked in warn and block mode in both stages. Verify: `npm test`. Reqs: spec "Hard rules always block".
- [ ] 2.3 Create `bridge/bash-policy.ts` (create): the Bash hard checks and the composed-segment split. Checks: sensitive tokens (matched on whole tokens, not substrings, so `.environment` and `myapp.pi.ts` pass); `cron.db`, `aurelia.db`, `audit.log`; the daemon path and any token whose basename is `aurelia`, except the exact `cron add|once` and exact `telegram react <chat> <message> <emoji>` shapes, tokenized with `tokenizeCronCommand` from `bridge/cron-cli-command.ts`, with no composition. Each segment split on `&&`, `||`, `;`, `|`, `&`, newline, `(`, `)`, backtick and `$(` is checked against the anchored destructive, dangerous-git, make and env rules. Done: `true && cat ~/.ssh/id_rsa` blocked; the tests in design D5 pass as allowed. Verify: `npm test` (cases in `bridge/bash-policy.test.ts`, create). Reqs: spec "Hard rules always block".
- [ ] 2.4 Edit `bridge/index.ts` sensitive-name matching (`DEFAULT_SENSITIVE_PATTERNS`, `isSensitivePath`): case-fold comparison; the sensitive directory itself (`.ssh`, `.aurelia/config`, `.notebooklm`, `.pi`) matches for Grep, Glob and LS; empty or `.` path resolves to cwd. Done: regression tests, one per gap, named after the gap. Verify: `npm test`. Invariant: Go default pattern lists are not edited.
- [ ] 2.5 Edit `bridge/index.ts` `isPathInsideCwd` and file-tool candidates: resolve `allowed_outside_cwd` entries with `resolvePathInput` at evaluation; run `canonicalPath` on each file-tool candidate. Done: an entry `~/x` allows `~/x/y`; an in-cwd symlink to `~/.ssh` is blocked. Verify: `npm test` (`bridge/tool-path-policy.test.ts`).
- [ ] 2.6 Edit `bridge/index.ts` `fetch_content` mapping and `isBlockedWebFetchURL`: map `fetch_content` to `url`; add 100.64.0.0/10 and fe80::/10. Done: `http://127.0.0.1/` and `http://100.64.1.1/` blocked; a public URL allowed. Verify: `npm test`.
- [ ] 2.7 Fail closed: the installed hook returns `block` with a reason when the policy throws, in both stages, and audits it. Done: a test forces a throw and expects a block. Verify: `npm test` (`bridge/tool-policy-enforcement.test.ts`, create).
- [ ] 2.8 Edit `internal/security/policy.go` (`SecurityConfig`: `soft_rules_enforced` bool, default false); `internal/bridge/protocol.go` (`RequestOptions`: `soft_rules_enforced` beside `cron_cli_path`); `internal/bridge/bridge.go` (`Bridge` gets `SetSoftRulesEnforced`, applied in `execute` before marshal, the only place the field is set); `cmd/aurelia/app.go` calls it once from config. Done: `BuildSecurityContext` output has no new field; the field is absent from the approval fingerprint. Verify: `go test ./internal/security/ ./internal/bridge/ ./internal/cron/`. Reqs: spec "Stage flag is not a security context field".
- [ ] 2.9 Audit rule codes only (no lane C work): each soft and hard decision carries a `rule` string on the existing `logAudit` entry. Done: the rule code appears in the audit entry in a test. Verify: `npm test` (`bridge/tool-policy-enforcement.test.ts`).

## 3. Audit record and summary (lane C) — not started in this step

- [ ] 3.1 Enforcement log file, `program` field from the fixed list, soft entries without command text (design D4). Verify: `npm test`.
- [ ] 3.2 Create `scripts/audit-summary.sh` (read-only) and a fixture `bridge/testdata/audit-sample.log`. Verify: `scripts/audit-summary.sh bridge/testdata/audit-sample.log`.

## 4. Validation and gates (lane D)

- [ ] 4.1 Run `make bridge`; the three bundles (`bridge/bundle.js`, `internal/bridge/bundle.js`, `internal/bridge/bundle.ts`) match. Verify: `cmp` on the three files and `go test ./internal/bridge/ -run Embedded`.
- [ ] 4.2 Run the full checks. Verify: `cd bridge && npm run typecheck && npm test`; `go build ./...`; `go vet ./...`; `go test ./... -short -count=1`.
- [ ] 4.3 Load `self-review` and run its structural comparison against the step 1 commit; record measured deltas and justified exceptions.
- [ ] 4.4 Igor gate (NAS, stage 1): deploy and read the enforcement log. Do not run without Igor's explicit OK.
- [ ] 4.5 Igor gate (NAS, stage 2). Precondition: the allowlist review recorded from the stage 1 audit (design migration plan). Then set `soft_rules_enforced: true`, restart, and confirm one `would_block` becomes `block`. Rollback: set `false` and restart. Do not run without Igor's explicit OK.

## Workflow follow-up

- Version bump, `CHANGELOG.md` entry, and merge to `stable/*` and `main` need Igor's approval, per `AGENTS.md`.
