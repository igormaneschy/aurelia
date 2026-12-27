## Context

- The SDK sends lowercase names (`read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`). `evaluateToolPolicy` (`bridge/index.ts:evaluateToolPolicy`) switches on capitalized names and reaches `default: allow` (`bridge/index.ts:evaluateToolPolicy`). Only the cron MCP gate (lowercase `mcp`, `evaluateCronMCPPolicy`) matches in production.
- The SDK filters registered tools through `RequestOptions.tools`, which is a closed allowlist (`translateAllowedTools`, `bridge/index.ts:waitForRegisteredTools`; `internal/security/extension_tools.go`). A name that reaches the hook is therefore one the profile granted. "Unlisted" means granted but not classified.
- Rules today: path rules for Read/Grep/Glob/LS/Write/Edit (`evaluatePathTool`, `bridge/index.ts:sensitiveInPiArea`); Bash steps 1-9 (destructive, exfiltration, env, dangerous git, unsafe make, cron CLI grant 5a, composition, git sensitive args, safe git and build/test, then `execute_safe` allowlist fail-closed); WebFetch URL guard (`isBlockedWebFetchURL`, `bridge/index.ts:evaluateToolPolicy`).
- Mode: `security.mode` (default `block`, `internal/config/config.go:defaultFileConfig`) is copied to `SecurityContext.Mode` (`internal/bridge/security.go:BuildSecurityContext`). Cron jobs use the same configured `secCfg` (`internal/cron/runtime.go:prepareJobRequest`, set at `cmd/aurelia/app.go:setupCronScheduler`). In this tree the cron runtime does not hard-code `block`; `block` is only the fallback when no config was set (`DefaultConfig`). The earlier statement that it does is stale.
- Approval fingerprint (`internal/cron/approval_request.go`) hashes Prompt, Provider, Model, Cwd, AllowedTools, DisallowedTools and the whole `SecurityContext`. Adding a `SecurityContext` field, changing allowlist output, or rewriting stored `sensitive_paths` / `allowed_outside_cwd` values changes every stored approval.
- Audit: `logAudit` (`bridge/index.ts:logAudit`) writes `[security] {json}` to stderr and `$AURELIA_HOME/audit.log` (default `~/.aurelia/audit.log`; 5 MB x 3 backups; lines capped at 16 KB). Every decision, allow included, is written. The Go `security.LogAudit` (`internal/security/audit.go:LogAudit`) has no production callers and is not wired.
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

**D1. One table, two spellings.** `bridge/tool-policy-map.ts` (create) owns name-to-class mapping. Classes: `path` (`read`, `write`, `edit`, `grep`, `find`, `ls` and the capitalized aliases), `shell` (`bash`), `url` (`fetch_content`, `WebFetch`), `search` (`web_search`, `web_search_premium`, `get_search_content`, `code_search`), `mcp` (`mcp`, `mcpScript`), `memory` (any name starting `memory_`), and `unlisted`. `translateToolName` (`bridge/index.ts:translateToolName`) reads the same table, so the allowlist and the policy cannot drift. The allowlist output must stay byte-identical because it feeds the fingerprint.

**D2. Unlisted tools.** Record in the record stage, deny in the enforce stage, reason `unlisted tool`. Effect on ai-memory: every memory tool the profile can grant (`internal/security/extension_tools.go`) matches the `memory` prefix, so it keeps working. Admin tools such as `memory_delete_page` are never granted under `execute_safe`, so they never reach the hook. Effect on other extensions: `mcp`, `mcpScript`, `code_search`, `fetch_content` and `get_search_content` are listed, so nothing changes today. A new pi-* extension tool is denied in enforce until it is added. Drift is caught by the registry test (task 1.4) and the Go parity test (task 1.5).

**D3. Hard and soft rules, two stages.** Hard rules block in every `security.mode`, as the existing sensitive-path write and granted-binary refusals already do. Soft rules return `allow` with `decision: "would_block"` in the record stage and `block` in the enforce stage. Enforcement of soft rules requires both effective mode `block` and `security.soft_rules_enforced` (`SecurityConfig`, default `false`); `warn` keeps recording soft violations. It travels as one request field beside `cron_cli_path` (`internal/bridge/protocol.go`), set by a single owner in `internal/bridge`, so no call site copies it. It is not a `SecurityContext` field, so the fingerprint does not change.
- Rejected: reuse `mode: warn|block`. `warn` also downgrades hard rules today, so it would turn the record stage into allow-everything.
- Rejected: a new `SecurityContext` field. It invalidates every stored approval.

**D4. Audit record.** `logAudit` (`bridge/index.ts:logAudit`) writes every decision to `audit.log` as before, with three added fields. `rule` is the stable code (`sensitive_path`, `bash_allowlist`, `outside_cwd`, `composition`, `unlisted_tool`, `destructive`, `exfiltration`, ...). `enforcement` is `enforced` for a block, `recorded` for a would-block, and absent for an allow. `program` is set for Bash: the command word of each segment after wrappers (`auditProgram`, `bridge/bash-policy.ts:auditProgram`). It is the basename when it is in the fixed list `AUDIT_PROGRAMS`, and `other` otherwise. A composed command records `other` when any segment runs a program outside the list, so a private program name never reaches the log. No `input_digest`: an unsalted hash of a short command can be guessed. `composition` is also set for Bash (stage 1 addition, `compositionShape`, `bridge/bash-composition.ts`): one of `simple`, `pipe`, `sequence`, `conditional`, `redirect`, `mixed` or `unknown`. It is a separate audit-only scanner: it reads operators outside quotes and decides nothing; decisions stay in `bridge/bash-policy.ts`, whose parser is unchanged. A subshell, a command substitution (`$(` or backticks, also inside double quotes), an unbalanced quote or an operator it does not model gives `unknown`. `2>&1`, `>&`, `&>` and `&>>` are `redirect`. The value is never arguments, text, names or counts, and `program` stays `other` for any unknown program. `scripts/audit-summary.sh` prints a `by composition` section only when a record carries the field; historical logs print as before; a value outside the enum prints as `(invalid)`, and a record without it as `-`. `AUDIT_PROGRAMS` is not expanded in this change. Binaries the policy names but the list lacks (`cargo`, `dotnet`, `gradle`, `mvn`, `bun`, `yarn`, `tsc`, `ncat`, `zsh`) are a decision for Igor, taken from the policy's own public names; no private log is read to find them.
- Block and would-block entries are also appended to `audit-enforcement.log` in the same folder, with the same 5 MB rotation and 3 backups (`writeAuditFile`, `enforcementLogPath`). Allowed calls are written only to `audit.log`.
- Soft entries (`isSoftRule`, `bridge/tool-policy-stage.ts`) carry no working directory and no agent name (`logAudit`). Their reasons are fixed strings with short static guidance (for example "run one command per call"), and a soft reason never includes the command excerpt, in either stage. Hard entries keep the redacted excerpt. `redactedCommandExcerpt` redacts before it cuts, so no key fragment survives; the cut can land inside the `[API_KEY_REDACTED]` marker, and the log then shows `[API_KEY_R`.
- Home folder: every string field is written with the home folder replaced by `~` before truncation (`tildeHome`). Both the written home and its canonical target are replaced, at a path boundary only, so `/home/user2` is not `/home/user`. The rule applies to `audit.log`, `audit-enforcement.log` and stderr, which all carry the same line.
- Stderr: the files are written before the stderr mirror (`writeAuditStderr`), and a stderr failure is best-effort (`bestEffortLog`). It never rejects the hook. The SDK turns a rejected `beforeToolCall` into an error result and does not run the tool (`pi-agent-core` `prepareToolCall`, `agent-loop.js:496-528`).
- File modes: both logs are created with mode 0600 inside a 0700 folder (`appendFileSync` and `mkdirSync` mode options). The mode applies only at creation, so an existing file keeps its mode and nothing is changed silently. No `audit.log` existed on the development Mac, so the mode of an existing file was not inspected.
- Failure: `writeAuditFile` catches write errors, and `installSecurityHook` wraps the audit call. A failing sink therefore neither breaks a tool call nor turns a block into an allow.
- Summary: `scripts/audit-summary.sh FILE...` is read-only and uses POSIX sh, awk and sort only. It prints blocked and would-block counts by rule, tool and program, the period and the malformed-line count, and accepts rotated copies.

**D5. Bash, stated honestly.**
- The lexer (`bridge/bash-policy.ts`, `parseBash`) splits a command into segments and words. Quotes are removed; `$'..'` and `$".."` are quoted words; `$( )` and backticks inside double quotes are scanned as commands of their own. Command rules judge lexed text only: each segment, the pipeline joined with `|`, and each segment after its wrappers (the `WRAPPERS` list in D5, and leading `NAME=value`). A quoted word containing whitespace becomes a placeholder, so prose (a commit message, a cron prompt) is not a command; the arguments of network tools (curl, wget, nc, ncat, scp, rsync) are judged as written. The raw command is judged only when quoting is unbalanced.
- Hard in every mode, command rules: destructive, exfiltration (keyword rules, so only the words they list), `env`, `printenv`, bare `export` and `export -p`, `echo` of a secret-looking variable (TOKEN, KEY, SECRET, PASS, CREDENTIAL, AUTH, any case), `rm -r` of `~`, `$HOME` or `${HOME}`, dangerous git, unsafe make, git sensitive args.
- Hard in every mode, token rules: any word whose value names a sensitive path or name (`.env`, `.ssh`, `.pi`, `.aurelia/config`, `.notebooklm`, `.git/config`, `id_rsa`, `id_ed25519`, `cron.db`, `aurelia.db`, `audit.log`), including a quoted word with no whitespace, the value after `=` (`--file=`, `F=`), and the command given to `bash -c`, `sh -c`, `eval` or `$( )`. The daemon binary, and any daemon CLI verb after wrappers, except the granted `cron add|once` and the exact `telegram react` shape.
- Nested shells are checked to depth 3. A payload inside a fourth shell is blocked (`nested_shell`).
- Wrappers that run a command (`timeout`, `gtimeout`, `stdbuf`, `ionice`, `setsid`, `caffeinate`, `unbuffer`, `doas`, `watch`, `env`, `nice`, `nohup`, `sudo`, `time`, `command`, `exec`, `xargs`) are stripped with their value options, and timeout's duration is skipped. xargs options that take a value (`-I`, `-n`, `-P`, `-L`, `-d`, `-E`, `-s`, `-a` and their long forms) are skipped with their values. ssh and sftp take the words after the host as a remote command, judged as a command. `rm` with a recursive flag (`-r`, `-rf`, `--recursive`, split forms) aimed at `~`, `$HOME` or a system root is hard. The command word is judged by basename, so `/bin/rm` is `rm`. `chmod` or `chown` followed later by a `-r` flag is destructive (one linear scan, `recursiveAfter`). Write and Edit anywhere under the two PI agent folders are hard, including `npm/node_modules`; reads keep the skill exemptions above.
- Soft in stage 1: `export NAME=value`, `echo $HOME` and other non-secret echoes (bash allowlist); composition and unbalanced quotes (`composition`).
- PI skills. The SDK presents skills from the agent folder's `skills/`, `context/`, `prompts/` and `AGENTS.md`; from installed packages at `<agent>/npm/node_modules/<pkg>/skills/`; and from `<cwd>/.pi/skills/` (`package-manager.js:addAutoDiscoveredResources`, `package-manager.js:getManagedNpmInstallPath`, `skills.js:addSkills`). Read, Grep, Glob and LS may open these in place. Names stay hard inside them, the canonical target of each symlink is judged, and a target outside these areas is judged in full. Write and Edit stay hard. Other `.pi` paths stay hard. `~/.agents/skills` is outside cwd and stays soft.
- Limits that remain. This is a guard against accidents and simple misuse. It is not isolation; OS confinement (a separate service account, sandboxing, no read access to the secrets) is the follow-up.
  - Interpreters: `python -c`, `node -e`, `perl -e`, `ruby -e`, `awk` with `system()`, `go run`, `npm run` scripts, and script files. The code they run is not read, so a credential read from inside it is not seen.
  - Heredoc bodies are lexed as commands, like any other text. A body line that names a sensitive word is hard: an accepted false positive. Backtick bodies are not quote-aware: the body runs to the next backtick.
  - Runtime-built names: `F=x; cat $F`, `$(printf ...)`, base64, `eval` of a variable.
  - Unlisted wrappers (for example `chroot`, `strace`, `flock`, `busybox`) hide the command they run. ssh and sftp options outside the value-flag list may shift which word is the host.
  - Bash writes into the PI agent folders (redirection, `cp`, `tee`) are not hard; only the Write and Edit tools are. A Bash word inside a skill folder is judged by name.
  - Exfiltration keyword rules match only the listed words (`token`, `secret`, `password`, `.env`, `id_rsa`, `-d @`, `| nc`). Prose that carries an exfiltration (a commit message, a cron prompt) is not checked.
  - Loopback exemption (review fix): only curl and wget are network tools; the other commands must be on a fixed allowlist (jq, grep, head, tail, tr, wc, cut, cat, echo, printf, cd, true, test, and exactly `python3 -m json.tool`). Any other command (socat, awk, php, openssl, sh, ...) removes the exemption. Leading assignments on a network command, and any assignment or export of proxy variables, CURL_HOME, WGETRC, HOME or XDG_CONFIG_HOME, remove it too.
  - File names in option values (`@file`, `name@file`, `f=@file`, `f=<file`, `-T`, `--upload-file`) are checked with the sensitive-name rules; a non-sensitive file sent to loopback keeps the exemption, stdin (`-`) does not.
  - `.curlrc` and `.wgetrc` are hard for Write and Edit paths and for Bash tokens that name them, in the bridge only. `exfiltration-stage.test.ts` proves these writes and mentions (`echo x > ~/.curlrc`, `tee`, `sort -o`, `cp`) are hard. It proves nothing about a config file that already exists: curl and wget still read `~/.curlrc` or `~/.wgetrc` on every run, and the exemption cannot see a proxy or header set there. That is the residual risk; `curl -q` is not required.
  - Exfiltration is judged per network stage: the stage's own words, the earlier stages of its `|` or `|&` pipeline, and every earlier assignment stage (`NAME=...`), so a value set in one stage and used by a later curl or wget is judged with the substitution that produced it. Unrelated stages joined by `&&`, `;` or newlines are not judged together, except through those assignments. Input that cannot be split (an open quote or substitution) falls back to judging the whole command with the same keyword rule. The keyword list is lexical, not a shell evaluation.
  - Code run inside an allowed command (for example `go test` running a test that reads secrets) and `ln -s` made by Bash.
  - Accepted false positives, kept because the rule is simple: `jq '.env' package.json`, `grep ".env" internal/`, and a commit message that is only `".env"`. A quoted word with no whitespace is judged as a word.
  - Stage 2 narrows the surface, because only allowlisted programs run and composition is blocked. It is still not a boundary against a determined payload.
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
| In-cwd symlinks leading outside | Include for file tools, using `canonicalPath` (`bridge/index.ts:canonicalPath`) on each candidate. Defer symlinks created by Bash (`ln -s` is soft and recorded) | Reuses the existing helper that handles dangling links and missing parents |
| Private ranges missing from the URL guard (100.64.0.0/10, fe80::/10) | Include | Cheap; Aurelia's model endpoints do not go through `fetch_content` (to verify) |
| Search query text (`web_search`) | Defer | Query inspection is a separate design; recorded by tool name |

**D8. Compatibility of stored approvals.** The change touches no fingerprint input. Task 2.6 pins the fingerprint of a fixed request as a golden value before and after.

## Impact on ordinary use

Verified by reading the code unless marked otherwise.

- `internal/pipeline/prompt_builder.go:buildTelegramInstructions`: the chat prompt tells the model to run `aurelia telegram react` through Bash. The exact daemon command is granted in both stages; shell composition is outside that grant.
- `internal/pipeline/prompt_builder.go:buildTelegramInstructions` and `:321`: Read, Write, Edit, Bash, Glob and Grep are offered when a cwd is set. Paths outside cwd break in stage 2.
- Shell composition (`&&`, `||`, `;`, `|`, `>`, `<`, `$(`, backticks, newlines; `bridge/index.ts:hasShellComposition`): `cd dir && make test`, `cmd 2>&1`, `cmd | head` are blocked in stage 2.
- Bash outside the allowlist under `execute_safe` (the build/test command list and the safe git prefixes in `bridge/index.ts`): `ls`, `cat`, `grep`, `rg`, `find`, `sed`, `head`, `tail`, `wc`, `mkdir`, `cp`, `mv`, `touch`, `python3`, `node`, `jq`, `sqlite3`, `curl` without secret words, `go run`, `npm install`, non-check `make` targets, and `git add`, `commit`, `push`, `merge`, `rebase`, `reset`, `restore`.
- `bridge/index.ts:DEFAULT_SENSITIVE_PATTERNS` patterns, stage 1 (new): `.env.*` blocks reading `.env.example`; `config.json` matches every file of that name, including project files; `*.pem` and `*.key` match any such file.
- Bash commands naming `.pi`, `.env` or `.git/config` (new in stage 1), including inspection of this repo's own config.
- Read, Write or Edit outside cwd, such as `~/.aurelia/...` or `~/.pi/...` memory, skill or agent files (stage 2). Whether the SDK's skill loading goes through `beforeToolCall` is unknown and not verified.
- Temp files or attachments outside cwd (`internal/pipeline/prompt_builder.go:effectiveCwdForContext` uses `DesktopTempDir`). Unknown whether they sit inside cwd.
- Cron jobs: the prompts and job list in `cron.db` were not read. Which jobs use non-allowlisted Bash or paths outside cwd is unknown.

## Risks / Trade-offs

- [False blocks from new hard rules, such as `.env.example` and `config.json`] → Mitigation: the record stage shows them before stage 2. Allowlisting a specific file is a separate decision.
- [Audit volume] Every call writes a line today. Mitigation: the separate enforcement file, and the summary script. The real volume is unknown until the NAS record is read.
- [Chat reactions] → Keep the exact `telegram react` grant covered by tests in both stages.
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
5. **Chat `aurelia telegram react`.** Allow only the exact granted form in both stages.
6. **Chat `mcp` proxy stays allowed for any configured server, recorded by server name.** Recommend keeping it and making a per-server allowlist a separate change.
7. **Recursive Grep content exposure: defer.** Recommend deferring; a bounded tree scan is more complexity than this change should carry.
8. **Credential directories to add: `.aws`, `.gnupg`, `.netrc`, `.kube`.** Recommend adding them as a directory class. Leave `.npmrc` out for now, since projects may read it.

## Decisions recorded

Igor approved the plan with these choices: hard rules block under `warn`; the stage switch is config (`security.soft_rules_enforced`), not code; the audit summary is a script, not a CLI subcommand; the other recommendations above are accepted; the exact `aurelia telegram react` form is allowed in both stages (D5); stage 2 needs the allowlist review in the migration plan.
