# Operations Guide

**Aurelia runs only on the NAS**, as the systemd **user** unit
`aurelia.service`. The Mac has no daemon at all — the old launchd agent
`com.aurelia.agent` was stopped and disabled at the 2026-11-07 cutover. The Mac
runs only the desktop client over an SSH streamlocal tunnel over Tailscale, and
the TUI client is disabled. There is no local fallback and no return path to a
local daemon.

On the Mac, client binaries and state live in
`~/Library/Application Support/Aurelia`, logs in `~/Library/Logs/Aurelia`,
the NAS tunnel socket in `~/Library/Application Support/Aurelia/nas.sock`, and
tunnel settings in `~/Workspaces/aurelia/.env.nas`. The NAS daemon keeps its state under
`/home/<nas-user>/.aurelia` (`~/.aurelia` on the NAS).

The authoritative runbook is [NAS_OPERATIONS.md](NAS_OPERATIONS.md). See also
[../desktop-rune/README.md](../desktop-rune/README.md) for the desktop client.

## Deploy

From the repo checkout on the Mac, the only deploy command is:

```bash
make deploy
```

It cross-compiles the Linux amd64 binary, uploads it to the NAS over SSH,
replaces `/home/<nas-user>/.aurelia/bin/aurelia` atomically (`.new` → `mv`,
keeping a timestamped backup of the previous binary) and runs
`systemctl --user restart aurelia.service`. On the Mac the SSH host and user
come from `~/Workspaces/aurelia/.env.nas` through the validated
`scripts/macos/env-nas.sh` helper (legacy `~/.aurelia/nas-tunnel.env` only as
a transition fallback when the new file is absent); override with
`NASH=<host> NAS_USER=<user> make deploy`.

If `bridge/index.ts` changed, run `make bridge` before `make deploy` so the
embedded bundle is current. There is no auto-deploy hook — the old post-commit
hook is disabled and must stay disabled.

Verify the live daemon after deploying:

```bash
ssh <nas-host> 'systemctl --user is-active aurelia.service; journalctl --user -u aurelia.service -n 50 --no-pager'
```

`aurelia.service` is a **user** unit: use `systemctl --user`, not plain
`sudo systemctl` (which reports "Unit aurelia.service not found").

## Quick reference

| Need | Where |
|---|---|
| NAS daemon status | `systemctl --user status aurelia.service` on the NAS |
| NAS restart | `systemctl --user restart aurelia.service` on the NAS |
| NAS logs | `journalctl --user -u aurelia.service` on the NAS |
| NAS memory | `systemctl --user status ai-memory.service` on the NAS |
| Mac tunnel | `launchctl print gui/$(id -u)/com.aurelia.nas-tunnel` |
| Mac tunnel logs | `~/Library/Logs/Aurelia/nas-tunnel.log` |
| Desktop (Mac) | `~/Applications/Aurelia.app` (Rune; NAS mode via `~/Library/Application Support/Aurelia/nas.sock`) |
| Telegram | NAS is the sole consumer; topics are auto-provisioned under `groups/<group-slug>/topics` (`/topic init` and `/group init` as fallbacks) |
| Memory | ai-memory is the only backend since 2026-11-07; rollback via binary/config backups on the NAS |
| TUI | disabled; do not delete `tui_sessions.db` (the desktop uses it) |

## CI and local validation (no daemon)

CI is defined by exactly two GitHub Actions workflows:

- `.github/workflows/ci.yml` — conservative impact selection (`changes` via
  `.github/scripts/ci_scope.py`), a single lint gate (`lint`, Go 1.27.0 with
  golangci-lint v2.13.2), a single security gate (`security`, gosec v2.30.0
  with the current include set and govulncheck v1.11.0), Go tests/build
  (`test-build`, coverage, `go test -race ./internal/pipeline
  ./internal/telegram ./internal/bridge` and the trimmed build), bridge
  typecheck/build/test/bundle sync (`bridge-typecheck`, Node 26.14.0), the
  conditional non-blocking `desktop-rune` job on macOS (Rust 1.100.1, Cargo
  tests for Rune and the IPC crate) restricted to distribution events
  (workflow_dispatch, `refs/tags/v*` pushes) — pull requests, branch pushes
  and release events never allocate macOS — and four explicit TUI jobs
  (`tui-linux-amd64`, `tui-linux-arm64`, `tui-darwin-amd64`,
  `tui-darwin-arm64`) using `.github/scripts/build_tui.sh` with artifact upload
  only on tag/manual runs, and the fail-closed `ci-required` aggregator
  (`final` profile).
- `.github/workflows/gitleaks.yml` — the single always-on `scan` secret scan
  (`gitleaks`), independent of impact selection and `ci-required`.

Run the same local checks before pushing — this does not start or deploy a
daemon:

```bash
make check
make race
python3 -m py_compile .github/scripts/ci_scope.py
python3 -m py_compile .github/scripts/ci_required.py
bash -n .github/scripts/build_tui.sh
go test ./internal/ciworkflow -count=1
```

`make check` runs `golangci-lint`, the incremental `gosec` ruleset,
`govulncheck`, `go test ./... -short -count=1`, `go vet ./...` and `make race`.
`make race` runs `go test -race ./internal/pipeline ./internal/telegram
./internal/bridge`. Use Go 1.27.0 with golangci-lint v2.13.2 for the lint gate
and Go 1.27.5 for the other Go jobs when reproducing CI locally.

## Session resume after deploy

Aurelia persists Telegram PI session references on the NAS in
`~/.aurelia/data/sessions.json`. After a deploy restarts the daemon, the next
message in the same `chatID/threadID/userID` resumes the saved `session_file`
as a cold session. Cold resume intentionally does not use `continue`, because
the bridge process that held live in-memory state was restarted.

## Cron recovery after restart

Cron executions are recorded as `running` before dispatch. On boot, the daemon
reconciles rows left by a previous process to `interrupted` before starting the
scheduler: `once` jobs are deactivated, recurring jobs keep their next run and
record `last_status=interrupted`. A graceful shutdown drains the scheduler; a
hard cgroup kill still leaves the `running` row, so the next boot records the
interruption instead of silently re-running the job. `KillMode=mixed` was tested
on 2026-12-08 and did not let ai-jail drain before the cgroup was terminated;
keep the default unit and rely on the running-row reconciliation.

## Bridge dispatch priority

Interactive requests dispatch ahead of cron and background work. One cron or
background request may use a reserved slot while interactive work is active; a
second lower-priority request waits, and background still yields to cron. This
prevents starvation under continuous interactive traffic.

## Cron concurrency

Up to two due cron jobs run concurrently. A third due job waits for a slot, and
the same job is never run twice concurrently. The bound is fixed at two; the
30-minute job timeout is unchanged.

## Cron MCP grants

A cron job receives MCP access only when its stored `mcp_servers` list is
non-empty (`--mcp-server`/`--mcp-servers`, or an agent's `mcp_servers`). The
review shows the resolved servers and a hash of their `mcp.json` entries; only
those servers are callable, every gateway call must name one of them, and
mutating actions/scripts are blocked. Any change to a permitted server's entry
invalidates the approval. On the capability-grant upgrade the store deletes all
approvals once; every job must be reviewed again.

## Runtime operations notes

- Bridge event proxies and the terminal-error drain stop with the query context;
  a bridge source that never closes cannot pin a goroutine after cancellation.
- `config.Load` writes through a temporary file and atomic rename; an already
  normalized config is not rewritten. Concurrent readers see the old or the new
  JSON, never a partial write.
- Structured logging starts immediately after config load. Legacy `log` lines are
  forwarded to slog with `component=legacy_log`; lines emitted before the config
  is read use the process defaults.
- Terminal bridge errors are summarized in the chat with a safe category message;
  the redacted raw error remains in the journal and runlog for diagnosis.

## Provider and model changes

Provider API keys and the bridge environment allowlist are read at daemon
startup. `/model` can switch among providers already configured, and the bot
refreshes the in-process environment after a model change. Adding a new provider
or rotating a key in `~/.aurelia/config/app.json` on the NAS requires a daemon restart:
`systemctl --user restart aurelia.service`.

## Runlog retention

Terminal runs older than `observability.retention_days` are pruned once at
startup and then daily while the daemon runs. Running runs and runs inside the
retention window are preserved; `retention_days: 0` disables automatic pruning.

## Bridge rebuild (TypeScript)

The bundle in `internal/bridge/bundle.js` is embedded into the Go binary via
`go:embed`. After editing `bridge/index.ts`:

```bash
make bridge     # rebuild the embedded bundle
make deploy     # ship it to the NAS
```

## Legacy local daemon (removed)

Before 2026-11-07 the daemon ran on the Mac under launchd. That setup is gone:
the plist, the launchd service targets and the local deploy target were removed
from the Makefile. Do not recreate a local daemon — it would not answer
Telegram and would conflict with the NAS consumer. Use `make deploy` for every
code change and [NAS_OPERATIONS.md](NAS_OPERATIONS.md) for operations.

## Cross-surface continuity validation (Telegram ↔ Rune)

Procedure for the live validation of ai-memory handoffs between Telegram and
Rune through the NAS daemon. The PI extension owns single-use acceptance;
Aurelia only projects evidence persisted in the conversation's PI session file.

Run this on an isolated test project on the NAS before marking task 2.4
complete. Use a dedicated project marker and a dedicated Telegram chat/topic
bound to it; do not reuse production projects, handoffs, or sessions, and do
not stop or restart the production ai-memory or aurelia services for this test.

1. Bind a Telegram conversation and a Rune session to the same test project cwd.
2. Telegram -> Rune: save a handoff in Telegram, then open the Rune session for
   the same project. The PI extension consumes the handoff in Rune and the Rune
   session shows one state banner (not transient) identifying the project and
   origin when available, without copying transcript; another session must not
   present the same handoff as new.
3. Rune -> Telegram: repeat in reverse. The first Telegram turn may emit one
   best-effort notice (confirmed resume with project/origin, unconfirmed state,
   or unavailable warning; absence of context stays silent); /status and
   /memory show the same state; another session must not present the consumed
   handoff again.
4. Concurrent: open two clients for the same project and attempt the same
   handoff. Only the session whose PI session file records the accepted
   handoff reports confirmation; a pending handoff count is never confirmation.
5. Isolation/outage: a conversation for another project or without a binding
   shows no external context and consumes nothing. Validate unavailable,
   degraded, error, and timeout branches with unit tests or a separate/blocked
   test instance without stopping production; the conversation continues with
   a context-unavailable warning, never declares a resume, and the reply does
   not wait for the provider timeout.
