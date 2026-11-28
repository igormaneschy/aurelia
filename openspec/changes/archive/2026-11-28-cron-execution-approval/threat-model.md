# AUR-028 — Threat model and implementation options

Status: analysis and proposal, not a deployed security guarantee. The 2026-11-28 read-only NAS probe below supplements the current checkout and the documented deployment history; it does not test an exploit or prove all effective sandbox rules.

## Assets and trust boundaries

- **Assets:** job definitions and delivery targets; authoritative grants and revocations; daemon/Telegram credentials; project files and external services reachable by tools; scheduler state.
- **Human:** the job owner, authenticated via an actual Telegram update and existing access controls. A claimed user ID in text, a CLI argument, or an LLM response is not an authenticated human action.
- **Agent:** can receive untrusted text and propose jobs. Depending on the effective profile it may use shell and other tools; exact reach depends on PI and bridge policies. Treat content from web, files, tools, model output, and follow-up job prompts as untrusted for authorization.
- **Daemon and scheduler:** trusted to validate Telegram updates, render exact review details, verify grants and dispatch. If the daemon or bot token is compromised, this approval mechanism cannot establish trustworthy human intent.
- **Local agent process with arbitrary shell:** a stronger attacker than untrusted prompt text alone. The bridge is launched with `exec.Command` and no configured child credential in `internal/bridge/bridge.go`; no separate identity is established there. OS inheritance suggests the same identity absent external isolation, but live process identity has not been measured.

## Evidence in the checkout

1. `internal/cron/service.go` extracts `Cwd` from `Prompt` when no cwd was provided; `internal/cron/store_schema.go` backfills existing rows. Thus cwd cannot establish provenance.
2. `internal/cron/runtime.go` can derive cwd from prompt and use `execute_safe`; an agent's explicit capability profile is another privilege path. `cmd/aurelia/app.go` registers and refreshes scheduled agents.
3. `cmd/aurelia/cron_cli.go` opens the same cron SQLite store as the daemon and takes owner/cwd from arguments. It is intended to be callable by the agent; neither the CLI nor those arguments authenticate a human.
4. `internal/cron/scheduler.go` reads due jobs, dispatches, and later updates state. A failed one-shot is deactivated, so returning an ordinary error for missing approval would lose its pending semantics. Updates based on an earlier snapshot also require a concurrency design.
5. `internal/telegram/bot_middleware.go` uses allowlist checks for sender and chat; callback handling exists. The future approval handler must explicitly recheck sender/owner, surface, target, nonce and reviewed version. This analysis does not claim the existing callback handler already does so for cron.
6. `internal/bridge/bridge.go` starts a child process with inherited credentials unless external OS policy changes them. `execute_safe` includes Bash and filesystem tools (`internal/security/profiles.go`); bridge checks are not established as a complete OS sandbox.
7. Creation and mutation inventories were enumerated in this checkout: Telegram slash and natural-language handlers (`internal/telegram/cron_handlers.go`, `commands.go`), the CLI (`cmd/aurelia/cron_cli.go`), agent follow-up instructions (`internal/cron/runtime.go`), startup scheduled-agent registration (`cmd/aurelia/app.go`), and store backfill (`internal/cron/store_schema.go`). No cron creation, mutation or dispatch surface exists in Desktop, IPC or the TUI in this checkout.

## NAS observations — read-only probe, 2026-11-28

- The `aurelia.service` user unit is active. `systemctl --user show` reported `NoNewPrivileges=yes`, `ProtectSystem=full`, `PrivateTmp=yes` and `PrivateUsers=no`. The service process tree listed `ai-jail`, `bwrap`, Aurelia and Node as the same personal OS user. This verifies process identities, not access by every individual tool.
- The root-owned installed launcher exists. The repository's `scripts/aurelia-jail.sh` starts the **whole daemon and children** under ai-jail/bubblewrap with the personal home mapped read/write and selected paths denied. `docs/NAS_OPERATIONS.md` records the deployed setup and explicitly states that it is accident prevention, not a hostile-code isolation boundary. The installed launcher contents and its complete runtime mount/Landlock rules were not compared in this probe.
- An SQLite immutable read-only aggregate query of the NAS cron store reported **0 total jobs and 0 active jobs**; no WAL existed when checked after the query. This is a point-in-time observation, not proof there can never be concurrent changes. No prompts or other job contents were read.
- The cron database belongs to the same personal OS user and is in the daemon's state directory. The NAS's UGREEN ACL behavior makes displayed mode bits alone insufficient for external-access conclusions; no direct mutation or access-bypass test was attempted. The shared identity and documented whole-daemon jail warrant treating direct store tampering as outside a product-only guarantee, not as an experimentally demonstrated exploit.
- The deployment runbook records a previously accepted choice of the personal owner account: UGREEN home privacy prevented the tested dedicated account from traversing the personal home, and adding it to the admin group was rejected. A separate worker identity therefore needs a new feasibility study; it is not a quick configuration change.
- The bridge's `translateAllowedTools` appends `mcp` and web utilities even when an allowlist exists unless explicitly denied; `evaluateToolPolicy` defaults to allow for unrecognized tool names. Whether a particular server/tool is available and permits a side effect depends on its configuration and runtime; this observation is not an end-to-end proof of a specific MCP write. A safe cron design cannot infer effect-free behavior merely from an `observe` or `read_only` label.

## Attack scenarios

| Scenario | Current or proposed concern | Required response |
|---|---|---|
| Untrusted content is included in a proposed prompt with `Set cwd to …` | Currently can select `execute_safe` without a separate grant | Treat content as proposal; deny elevated dispatch until confirmed |
| Agent invokes `cron add --cwd … --owner-user-id …` | CLI flags are caller assertions | Create only unapproved proposals; never expose CLI-only approval |
| Wrong user clicks approval or old button is replayed | Whitelist alone does not bind the exact job | Authorize sender, bind reviewed revision and expiry, consume once atomically |
| Job, agent config, tool set or cwd changes after review | Approval could be reused for more capability or different work | Compare canonical immutable approval snapshot with current effective execution; invalidate on mismatch |
| Direct modification of SQLite/grant state by same-UID shell | Store flag and unprotected signing key can be forged or replaced | Require a proven isolation boundary for adversarial same-UID shell, or explicitly exclude it from the guarantee |
| Symlink, executable, script, project file or remote dependency changes | Even identical job text can execute different effects | Show general permissions honestly; do not claim reproducible commands or a cwd sandbox; add isolation if those effects must be bounded |
| Tool configuration or MCP server has external side effects | A profile labelled read-only may still call effectful tools | Enumerate effective tools; deny unclassified or side-effecting tools without appropriate grant |

## Options

### A. Product-level confirmation on the current deployment

Use a verified Telegram update and a durable grant bound to a canonical job revision; enforce fail-closed at dispatch. Eliminate prompt/cwd and CLI/profile implicit authorization and cover races. Assume the local machine, daemon, cron store, credentials, and any shell with access to them are trusted. This addresses unintended promotion from proposed text and prevents normal CLI use from impersonating consent, but **does not protect against arbitrary same-UID shell or local database tampering**. It is not an OS security boundary. This assumption must be surfaced in user-facing documentation and security review; direct DB modification is an explicit non-goal, not a test claimed to pass.

### B. Strong isolation plus confirmation

Separate the trusted daemon/approval store and credentials from the PI bridge and its tool processes using independently verified OS isolation, e.g. a dedicated worker identity and constrained IPC/filesystem access. No exact mechanism is selected: privilege setup, `systemd --user` constraints, cross-UID IPC authentication, child process containment, bridge/SDK credential access, project permissions, lifecycle/deployment, and tool integration need a proof of feasibility on the NAS. Ensure workers cannot write approval state, access signing keys or impersonate Telegram/daemon; approved capabilities must not bypass the isolation. UID separation alone is insufficient without checking writable binaries, IPC, configuration, symlinks, credentials and privilege-escalation paths. This is significantly broader than the immediate AUR-028 prompt authorization fix.

### C. Disable elevated cron dispatch until strong isolation exists

Reject or retain pending every job requesting writes/shell, regardless of approval, until option B is designed and verified. This provides a safer interim posture with reduced functionality. Any read-only execution still needs classification of effectful extension/MCP tools and protection against agents modifying scheduler code/state; this is not a claim of resistance to a compromised host.

## Recommendation and decision gate

Given the verified empty store and existing accepted deployment model, recommend **A as an immediate product-level hardening**, explicitly scoped to model/prompt-level threats and trusted local processes; separately plan B if resistance to arbitrary local agent shell is a requirement. The current user-unit/ai-jail setup is useful defense in depth but does not itself make A a strong hostile-shell boundary. If the desired promise is protection against a malicious same-UID shell today, A is insufficient: choose C until B is proven. No implementation or deployment may describe A as the stronger guarantee.

References: systemd execution and sandbox constraints: https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html ; Linux file credentials: https://man7.org/linux/man-pages/man7/credentials.7.html ; process tracing restrictions: https://man7.org/linux/man-pages/man2/ptrace.2.html . These references describe general mechanisms, not this NAS's current configuration.
