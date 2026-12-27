## 1. Store, schema, and service (CLI origin)

- [x] Add versioned `cron.db` schema migration for the activation-card outbox table keyed by job id (`internal/cron/store_schema.go`); test migration on an existing database.
- [x] Insert the outbox row in the same transaction as CLI job creation; deleting or approving a job retires the row.
- [x] Add CLI `--thread-id` flag in `cmd/aurelia/cron_cli.go` and pass it through `AddRecurringJob`/`AddOnceJob` (`internal/cron/service.go`).
- [x] Validate placement against the owner's authorization in the daemon service; fall back to the owner's private chat when unauthorized, updating the delivery target before card presentation; if no authorized destination exists, send no card and log the failure.
- [x] Enforce expired one-shot rejection inside `saveApprovalAtRevision` (`internal/cron/approval_store.go`) by having `ApprovalReviews` pass its injected clock's `now` into it (the store has no clock), for every approval including private review (handler check is friendly-message only); replace the private-review warning that an overdue job may run immediately with a cannot-be-approved warning.
- [x] Tests: forged CLI origin (no authority granted), unauthorized thread falls back to private chat, no authorized destination sends no card and logs, outbox row written atomically with job creation, existing approvals survive upgrade, approval rejected at and after `RunAt` and allowed before it.

## 2. Parser fidelity and schedule validation

- [x] Match on a normalized copy but slice the task from the original text via a rune-offset map built during normalization (handling deletions and expansions) in `internal/telegram/cron_fast_parse.go`.
- [x] Require the stored task to be a literal substring of the message on the LLM path.
- [x] Add the Portuguese schedule formatter (common patterns, safe generic fallback, never raw cron in the main message).
- [x] Tests: accented task preserved byte-for-byte, non-substring LLM task rejected, formatter covers common patterns and falls back safely, invalid schedule rejected, ambiguous schedule creates no job, past one-shot schedule creates no job.

## 3. Presenter, direct creation, and Ativar

- [x] New focused presenter/activation module in `internal/telegram` used by creation reply, cards, and menu; Portuguese reply with task, schedule, next run in profile timezone (fallback UTC, named), and delivery place; Pausar/Detalhes/Excluir when active, Ativar/Detalhes/Excluir when pending; UUID and cron only under Detalhes; keep the private-chat "Revisar" action alongside Ativar in pending detail.
- [x] Direct-request path in the Telegram text handler: create, then `Begin` + `Confirm` in-process; any failure leaves the job pending with Ativar. Directness computed in `BotController` from the live message and passed explicitly on both paths (`/cron add|once`: `handleCronCommand` -> `handleCronCreateCommand` -> `CronCommandHandler.CreateCronJobFromCommand`; natural language: `cmdCronCreate` -> `createCronJob`; other `/cron` verbs: `CronCommandHandler.HandleText`); own voice is direct, forwarded text/voice is not, replying to a message does not disqualify the sender's own text, only own text is parsed (never quoted/document content). Eligibility requires stored empty `MCPServers`, stored `AllowMemoryAdmin` false, and prepared profile at most `execute_safe`.
- [x] Add side-effect-free exported `ReviewDigest` helper in `internal/cron` sharing `Begin`'s preparation (no token allocated), returning presentation data plus a digest for card rendering only; it must never be used for the tap comparison.
- [x] Ativar handler: owner check, expired one-shot rejection, `Begin` (which returns the fixed 16-hex digest on `ApprovalReview`, computed from the same definition and request hashes it stores for the pending token), compare THAT digest with the callback, then call `Confirm` with that token; equal confirms, different refreshes the card and requires another tap. Callback fits 64 bytes (test).
- [x] Tests: non-owner tap rejected, stale digest refreshes card, a change between card and `Begin` refreshes the card, a change between `Begin` and `Confirm` is rejected by `Confirm`, digest stable across re-preparation of unchanged job, expired one-shot not confirmed, approval failure stays pending, forwarded message and forwarded voice stay pending, own voice is direct, reply-to-own-text is direct, quoted content is not parsed, direct `/cron add` with `--mcp-server` stays pending, direct `/cron add` with `--allow-memory-admin` stays pending, privileged profile stays pending, group Detalhes redaction, restart preserves Ativar (no in-memory token), `ReviewDigest` allocates no pending token.

## 4. Card dispatcher wiring

- [x] Daemon poll of only the outbox table on the existing 15s cycle (`cmd/aurelia/app.go`); mark sent only after successful Telegram send, bounded retries, per-poll cap, harmless duplicates.
- [x] Tests: legacy pending job gets no card, Telegram-created pending job uses creation reply only, duplicate card is harmless, an unauthorized originating thread never receives the card; it falls back to the owner's private chat, no authorized destination sends no card and logs the failure, group unsafe content (over display limit, hidden/control characters, secret/sensitive-path prompt) withholds task text in every group confirmation, card and detail, active or pending, omits Ativar when pending, and leaves an active job active.

## 5. Bridge policy and prompts

- [x] Allow only the exact daemon executable path followed by `cron add|once`, per design decision 6: the strict tokenizer runs after the destructive, exfiltration, environment, dangerous-git and make checks and replaces the composition check for this command; `--cwd` is accepted as an absolute path; `Write`/`Edit` cannot target the granted path; no CLI without Bash or a known daemon path or in a TUI session; `bridge.SecurityContext` unchanged (`bridge/index.ts`).
- [x] Update both prompt copies (`internal/pipeline/prompt_builder.go:588-620`, `internal/cron/runtime.go:533-569`) to describe the Ativar card instead of private `/cron review`, and drop `list`/`del`/`pause`/`resume` instructions from both.
- [x] Tests: bridge blocks `del`/`pause`/`resume`/`list`, composition, and `$`/backtick/CR/LF/NUL; allows exact-path `add`/`once` only; empty executable path does not advertise the CLI; longest activation callback fits 64 bytes (16-hex digest). Rebuild with `make bridge` and commit both bundles.

## 6. Final checks and gates

- [x] Run `go test ./... -short`, `go vet ./...`, `go build ./...`.
- [x] Run `cd bridge && npm run typecheck && npm test`.
- [x] Run `openspec validate cron-in-topic-activation --strict` and confirm `openspec status --change cron-in-topic-activation --json` reports `isPlanningComplete: true`.
- [x] Load `self-review` and run its diff comparison; resolve regressions.
- [x] Igor-approval gate: live NAS validation (`make deploy`, topic creation, restart scenario).
- [x] Igor-approval gate: promotion to `stable/*`, then `main`. Evidência: `feature/cron-in-topic-activation` (`b441002`) é ancestral de `main` pelo merge de `stable/tool-policy-enforcement` (PR #137, `ea20b78`, tag `v0.72.0`); não há branch `stable/cron-in-topic-activation` próprio.
- [x] Igor-approval gate: version bump and `CHANGELOG.md` entry.
- [x] Igor-requested gate: update `decisions/cron-autorizacao-humana-vinculada.md` wiki page. Revisada em 27/12/2026 contra `ea20b78` (page_id `01a2b959-8527-729a-b197-90b5607b440b`).
