## Context

- The SDK sends lowercase names (`read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`). `evaluateToolPolicy` (`bridge/index.ts:1876`) switches on capitalized names and reaches `default: allow` (`bridge/index.ts:~2018`). Only the cron MCP gate (lowercase `mcp`, `evaluateCronMCPPolicy`) matches in production.
- The SDK filters registered tools through `RequestOptions.tools`, which is a closed allowlist (`translateAllowedTools`, `bridge/index.ts:~1220`; `internal/security/extension_tools.go`). A name that reaches the hook is therefore one the profile granted. "Unlisted" means granted but not classified.
- Rules today: path rules for Read/Grep/Glob/LS/Write/Edit (`evaluatePathTool`, `bridge/index.ts:1844`); Bash steps 1-9 (destructive, exfiltration, env, dangerous git, unsafe make, cron CLI grant 5a, composition, git sensitive args, safe git and build/test, then `execute_safe` allowlist fail-closed); WebFetch URL guard (`isBlockedWebFetchURL`, `bridge/index.ts:1621`).
- Mode: `security.mode` (default `block`, `internal/config/config.go:429-442`) is copied to `SecurityContext.Mode` (`internal/bridge/security.go:35`). Cron jobs use the same configured `secCfg` (`internal/cron/runtime.go:479`, set at `cmd/aurelia/app.go:441`). In this tree the cron runtime does not hard-code `block`; `block` is only the fallback when no config was set (`DefaultConfig`). The earlier statement that it does is stale.
- Approval fingerprint (`internal/cron/approval_request.go:24-50`) hashes Prompt, Provider, Model, Cwd, AllowedTools, DisallowedTools and the whole `SecurityContext`. Adding a `SecurityContext` field, changing allowlist output, or rewriting stored `sensitive_paths` / `allowed_outside_cwd` values changes every stored approval.
- Audit: `logAudit` (`bridge/index.ts:2124`) writes `[security] {json}` to stderr and `$AURELIA_HOME/audit.log` (default `~/.aurelia/audit.log`; 5 MB x 3 backups; lines capped at 16 KB). Every decision, allow included, is written. The Go `security.LogAudit` (`internal/security/audit.go:87`) has no production callers and is not wired.
- The cron CLI grant (rule 5a, `isAllowedCronCLICommand`) runs before composition and the allowlist.

## Goals / Non-Goals

**Goals:**
- One table maps every tool name the bridge can expose to a policy class, in both spellings, with no fail-open default for a known class.
- Hard rules block now; soft rules are recorded for review and enforced after review.
- Approvals, `SecurityContext`, allowlist output and the cron CLI grant stay unchanged.

**Non-Goals:**
- A sandbox. The policy is path and string checking. OS confinement is a separate change (see Bash below).
- Per-server MCP allowlists in chat, inspection of search query text, recursive Grep content filtering, and detection of obfuscated shell.

## Decisions

**D1. One table, two spellings.** `bridge/tool-policy-map.ts` (create) owns name-to-class mapping. Classes: `path` (`read`, `write`, `edit`, `grep`, `find`, `ls` and the capitalized aliases), `shell` (`bash`), `url` (`fetch_content`, `WebFetch`), `search` (`web_search`, `web_search_premium`, `get_search_content`, `code_search`), `mcp` (`mcp`, `mcpScript`), `memory` (any name starting `memory_`), and `unlisted`. `translateToolName` (`bridge/index.ts:1158`) reads the same table, so the allowlist and the policy cannot drift. The allowlist output must stay byte-identical because it feeds the fingerprint.

**D2. Unlisted tools.** Record in the record stage, deny in the enforce stage, reason `unlisted tool`. Effect on ai-memory: every memory tool the profile can grant (`internal/security/extension_tools.go`) matches the `memory` prefix, so it keeps working. Admin tools such as `memory_delete_page` are never granted under `execute_safe`, so they never reach the hook. Effect on other extensions: `mcp`, `mcpScript`, `code_search`, `fetch_content` and `get_search_content` are listed, so nothing changes today. A new pi-* extension tool is denied in enforce until it is added. Drift is caught by the registry test (task 1.4) and the Go parity test (task 1.5).

**D3. Hard and soft rules, two stages.** Hard rules block in every `security.mode`, as the existing sensitive-path write and granted-binary refusals already do. Soft rules return `allow` with `decision: "would_block"` in the record stage and `block` in the enforce stage. The stage is `security.soft_rules_enforced` (`SecurityConfig`, default `false`). It travels as one request field beside `cron_cli_path` (`internal/bridge/protocol.go:49`), set by a single owner in `internal/bridge`, so no call site copies it. It is not a `SecurityContext` field, so the fingerprint does not change.
- Rejected: reuse `mode: warn|block`. `warn` also downgrades hard rules today, so it would turn the record stage into allow-everything.
- Rejected: a new `SecurityContext` field. It invalidates every stored approval.

**D4. Audit record.** Reuse `logAudit`. Add `rule` (stable code, e.g. `sensitive_path`, `bash_allowlist`, `outside_cwd`, `composition`, `private_url`, `unlisted_tool`), `enforcement` (`enforced` or `recorded`), `program` for Bash: the basename of the first token when it is in a fixed list of known programs (`go`, `npm`, `npx`, `git`, `make`, `ls`, `cat`, `grep`, `rg`, `find`, `sed`, `head`, `tail`, `wc`, `python3`, `node`, `jq`, `sqlite3`, `curl`, `cp`, `mv`, `mkdir`, `touch`, `aurelia`); otherwise `other`. Environment assignments such as `TOKEN=abc cmd` and paths are never recorded as text. No `input_digest`: an unsalted hash of a short command can be guessed, so it is not justified. Soft decisions drop the command excerpt. Hard decisions keep today's redacted excerpt. Block and would-block entries are also appended to `audit-enforcement.log` in the same directory with the same rotation constants, so allowed traffic cannot evict them. `scripts/audit-summary.sh` (read-only) counts them by rule, tool and decision.

**D5. Bash, stated honestly.**
- Stage 1 blocks: destructive, exfiltration, env, dangerous git and unsafe make (existing rules, now effective); any Bash token naming a sensitive path (`.env`, `.ssh`, `.pi`, `.aurelia/config`, `.notebooklm`, `.git/config`, `id_rsa`, `id_ed25519`, `cron.db`, `aurelia.db`, `audit.log`); the daemon binary path, except the exact grants: `cron add|once`, and the exact `telegram react <chat> <message> <emoji>` shape that `internal/pipeline/prompt_builder.go` tells the model to use; and any other daemon CLI verb. Bash checks run on every composed segment, not only the first.
- Not stopped by any policy in this change: paths built at runtime (`$(printf ...)`, base64, `python -c` with computed names), symlinks made by Bash (`ln -s`), and code that runs inside an allowed command (for example `go test` with a test file that reads secrets). Stage 2 narrows the surface, because only allowlisted programs run and composition is blocked. It is still not a boundary against a determined payload.
- Approval forgery through `cron.db`: the policy blocks only the literal token. The real protection is OS-level (a service account and `ProtectHome`/`InaccessiblePaths` in the systemd unit). That is a separate change; the installed NAS unit was not inspected.

**D6. Cron in stage 1.**
- Jobs use the configured mode. Under `block`, hard rules block and soft rules are recorded. Under `warn`, hard rules still block, which is new, and soft rules are recorded.
- Jobs that pass today only because lowercase names bypass the hook are affected: reads of `.env*`, `config.json`, `.pi/*`; Bash with destructive, exfiltration or env patterns; `aurelia cron del|pause|resume|list`. Jobs whose only issue is non-allowlisted Bash keep running in stage 1 and break in stage 2.
- The cron CLI grant: exact `aurelia cron add|once` keeps passing because rule 5a runs before the soft rules. A composed form such as `cd x && aurelia cron add` is soft: recorded in stage 1, blocked in stage 2. The grant overrides no hard rule.

**D7. Gap decisions.**

| Gap | Decision | Reason |
|---|---|---|
| Grep with no path or `.` in a sensitive cwd | Include the root check: empty or `.` resolves to cwd, and cwd is checked as a directory. Defer recursive content filtering | Content exposure needs a bounded scan of the tree; deferred and recorded as not prevented |
| Grep/Glob/LS on `.ssh`, `.aurelia/config` itself | Include: directory names match as directories | Cheap; a class rule over credential directories |
| Case-insensitive credential names (macOS) | Include: case-fold matching in the bridge only | One function; config values are not rewritten, so the fingerprint is unchanged |
| `allowed_outside_cwd` entries with `~` | Include: resolve each entry with `resolvePathInput` at evaluation time | Entries fail closed today; the config value is not rewritten |
| In-cwd symlinks leading outside | Include for file tools, using `canonicalPath` (`bridge/index.ts:1751`) on each candidate. Defer symlinks created by Bash (`ln -s` is soft and recorded) | Reuses the existing helper that handles dangling links and missing parents |
| Private ranges missing from the URL guard (100.64.0.0/10, fe80::/10) | Include | Cheap; Aurelia's model endpoints do not go through `fetch_content` (to verify) |
| Search query text (`web_search`) | Defer | Query inspection is a separate design; recorded by tool name |

**D8. Compatibility of stored approvals.** The change touches no fingerprint input. Task 2.6 pins the fingerprint of a fixed request as a golden value before and after.

## Impact on ordinary use

Verified by reading the code unless marked otherwise.

- `internal/pipeline/prompt_builder.go:245-250`: the chat prompt tells the model to run `aurelia telegram react` through Bash. That is not on the allowlist, so it is blocked in stage 2.
- `internal/pipeline/prompt_builder.go:261` and `:321`: Read, Write, Edit, Bash, Glob and Grep are offered when a cwd is set. Paths outside cwd break in stage 2.
- Shell composition (`&&`, `||`, `;`, `|`, `>`, `<`, `$(`, backticks, newlines; `bridge/index.ts:1406`): `cd dir && make test`, `cmd 2>&1`, `cmd | head` are blocked in stage 2.
- Bash outside the allowlist under `execute_safe` (`bridge/index.ts:~1478-1530` build/test list; `bridge/index.ts:1546-1555` safe git prefixes): `ls`, `cat`, `grep`, `rg`, `find`, `sed`, `head`, `tail`, `wc`, `mkdir`, `cp`, `mv`, `touch`, `python3`, `node`, `jq`, `sqlite3`, `curl` without secret words, `go run`, `npm install`, non-check `make` targets, and `git add`, `commit`, `push`, `merge`, `rebase`, `reset`, `restore`.
- `bridge/index.ts:1298` patterns, stage 1 (new): `.env.*` blocks reading `.env.example`; `config.json` matches every file of that name, including project files; `*.pem` and `*.key` match any such file.
- Bash commands naming `.pi`, `.env` or `.git/config` (new in stage 1), including inspection of this repo's own config.
- Read, Write or Edit outside cwd, such as `~/.aurelia/...` or `~/.pi/...` memory, skill or agent files (stage 2). Whether the SDK's skill loading goes through `beforeToolCall` is unknown and not verified.
- Temp files or attachments outside cwd (`internal/pipeline/prompt_builder.go:183` uses `DesktopTempDir`). Unknown whether they sit inside cwd.
- Cron jobs: the prompts and job list in `cron.db` were not read. Which jobs use non-allowlisted Bash or paths outside cwd is unknown.

## Risks / Trade-offs

- [False blocks from new hard rules, such as `.env.example` and `config.json`] → Mitigation: the record stage shows them before stage 2. Allowlisting a specific file is a separate decision.
- [Audit volume] Every call writes a line today. Mitigation: the separate enforcement file, and the summary script. The real volume is unknown until the NAS record is read.
- [Chat reactions break in stage 2] → Mitigation: an explicit decision for Igor (add `aurelia telegram react` to the allowlist, or keep soft rules off for chat).
- [Ordering with `cron-in-topic-activation`] This change builds on its bridge code. Merge that change first.

## Migration Plan and rollback

1. Ship stage 1 (`soft_rules_enforced: false`). Hard rules are active immediately.
2. Read the record with `scripts/audit-summary.sh` over the review window. Igor decides.
   **Precondition for stage 2:** an allowlist review recorded from that data, listing each Bash program and composed form the agent used and whether to allow it (for example `ls`, `cat`, `git add`, `git commit`, `git push`, and `cd x && make`). Stage 2 is not enabled until the allowlist is updated.
3. Stage 2: set `soft_rules_enforced: true` and restart the daemon.
- Rollback from stage 2 to stage 1: set the flag to `false` and restart. No code change needed.
- Rollback of hard rules: revert the commit, rebuild the bridge (`make bridge`), and deploy (`make deploy`).

## Invariants

- No bridge decision depends on a capitalized name alone. Every exposed name has exactly one class.
- A known class never falls through to allow.
- `SecurityContext`, `AllowedTools`, `DisallowedTools` and the stored config values are not rewritten by this change.
- Audit lines contain no command text for soft decisions and pass through the existing redaction.
- The cron CLI grant allows exactly `aurelia cron add|once` at the daemon path.

## Open Questions

None that change specs or tasks. Choices below are for Igor.

## Decisions for Igor

1. **Hard rules block under `warn` too.** Recommend yes. Otherwise `warn` leaves credential reads open, the same gap as today.
2. **Unlisted tools: prefix class for `memory_`, explicit list for other extensions.** Recommend this, with the parity tests, so new ai-memory tools work without a bridge release.
3. **Stage switch in config (request field), not code.** Recommend config, so rollback needs a restart and no deploy.
4. **Audit: separate enforcement file plus a script, not a new CLI subcommand.** Recommend this to keep the CLI surface unchanged.
5. **Chat `aurelia telegram react`.** Recommend adding that exact command shape to the allowlist before stage 2, so reactions keep working. Otherwise stage 2 breaks them.
6. **Chat `mcp` proxy stays allowed for any configured server, recorded by server name.** Recommend keeping it and making a per-server allowlist a separate change.
7. **Recursive Grep content exposure: defer.** Recommend deferring; a bounded tree scan is more complexity than this change should carry.
8. **Credential directories to add: `.aws`, `.gnupg`, `.netrc`, `.kube`.** Recommend adding them as a directory class. Leave `.npmrc` out for now, since projects may read it.

## Decisions recorded

Igor approved the plan with these choices: hard rules block under `warn`; the stage switch is config (`security.soft_rules_enforced`), not code; the audit summary is a script, not a CLI subcommand; the other recommendations above are accepted; `aurelia telegram react` is allowed in stage 1 (D5); stage 2 needs the allowlist review in the migration plan.