## Why

The bridge security hook (`evaluateToolPolicy` in `bridge/index.ts`) switches on capitalized tool names (`Read`, `Bash`, `WebFetch`), but the PI SDK sends lowercase names (`read`, `bash`, `grep`, `find`, `ls`, `write`, `edit`). Every SDK call therefore reaches `default: allow`. Reproduced on the SDK agent loop with real `read` and `bash` tools: a read outside cwd and `whoami` both ran, while the same calls with capitalized names were blocked. The cron MCP gate works only because it matches lowercase `mcp`. `fetch_content` can reach `http://127.0.0.1/` because the URL guard sits under `WebFetch`. Existing tests use capitalized names, which hid this. The guard-rails described in `concepts/security-guard-rails` are therefore not enforced in production.

Fixing the names alone is not enough. Enforcement makes the existing rules run for the first time, and some of them (non-allowlisted Bash under `execute_safe`, shell composition) would refuse ordinary work. The change therefore enforces the credential, destructive, exfiltration and daemon-integrity rules at once, and records the broader rules for review before enforcing them.

## What Changes

- One normalization table maps SDK and extension tool names, in both spellings, to a policy class. Every tool the bridge can expose has an entry. A name with no entry is `unlisted`: recorded in the record stage, denied in the enforce stage.
- **Hard rules** always block, in every `security.mode`: sensitive credential and state paths for file tools, writes to the granted daemon binary, destructive, exfiltration, environment and dangerous-git commands, unsafe make, private URLs for `fetch_content`, and new Bash checks for sensitive path names, `cron.db`/`aurelia.db`, the daemon binary and daemon CLI verbs other than `cron add|once` and the exact `telegram react` shape.
- **Soft rules** (Bash outside the `execute_safe` allowlist, shell composition, file paths outside cwd, unlisted tools) are recorded as `would_block` and allowed in the record stage (stage 1, the deploy default). They are enforced only after Igor reviews the record (stage 2), when `security.soft_rules_enforced` is true and the effective mode is `block`. In `warn` mode soft violations remain recorded.
- Audit entries gain `rule`, `enforcement` and, for Bash, a program from `AUDIT_PROGRAMS` or `other`. Soft decisions omit command text and input digests. The existing bridge `logAudit` path is reused. Block and would-block entries are also written to a second file with the same rotation, so allowed traffic cannot evict them. A read-only summary script counts them.
- Gaps closed in the bridge: case-insensitive credential names, the sensitive directory itself for Grep/Glob/LS, `~` in `allowed_outside_cwd`, symlinks inside cwd for file tools, and a few private ranges missing from the URL guard.
- **BREAKING (behavior)**: after stage 1, reads of `.env*`, `config.json`, `.pi/*` and similar paths, Bash naming credential paths, and `aurelia cron del|pause|resume|list` from agents are blocked. These were silently allowed before. In stage 2, Bash outside the allowlist, composed commands and file access outside cwd are also blocked. The exact granted `telegram react` form remains allowed in both stages.
- Unchanged: `SecurityContext` fields, `AllowedTools` and `DisallowedTools` output, stored `sensitive_paths` and `allowed_outside_cwd` values, the approval fingerprint, and the exact `aurelia cron add|once` grant.

## Capabilities

### New Capabilities

- `bridge-tool-policy`: mapping of every exposed tool name to a policy class, hard and soft rule enforcement with the record and enforce stages, and the redacted audit record of bridge tool decisions.

### Modified Capabilities

- None. `pi-sdk-bridge` requirement A4 already requires the hook to enforce security; this change makes that true for SDK names without changing its text.

## Impact

- `bridge/index.ts` (`translateToolName`, `evaluateToolPolicy`, path and URL helpers, `logAudit`, `installSecurityHook`); new `bridge/tool-policy-map.ts` and `bridge/tool-policy-stage.ts`; rebuilt `bridge/bundle.js` and `internal/bridge/bundle.ts`.
- Go: `internal/security/policy.go` (new `soft_rules_enforced` field, default false), `internal/bridge/protocol.go` (request field next to `cron_cli_path`), `internal/bridge` request owner (one place sets the field), and tests in `internal/security`, `internal/cron` and `internal/bridge`.
- `scripts/audit-summary.sh` (new, read-only).
- Depends on the bridge code of `cron-in-topic-activation` (the cron CLI grant in rule 5a). Merge or stack after that change.
- Out of scope: systemd hardening of the NAS unit (separate change; `scripts/aurelia.service.tmpl` has no `ProtectHome`, and the installed unit was not inspected); a per-server MCP allowlist for chat-mode `mcp`; inspection of search query text; recursive Grep content filtering; Bash obfuscation detection; changes to prompts.
