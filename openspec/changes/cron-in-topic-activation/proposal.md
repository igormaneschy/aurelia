## Why

Cron creation is currently a dead end in Telegram and for the agent. Review and approval work only in private chat, `/cron add` and `/cron once` reply with plain text containing only a UUID and a cron expression, and natural-language scheduling lowercases and strips accents from the text that becomes the stored prompt, damaging paths and URLs. The `aurelia cron` CLI always stores thread `0` and writes `cron.db` in a separate process, so a job created from a topic is detached from where the user asked for it. The agent prompt orders use of that CLI, but bridge policy blocks it under the default `execute_safe` profile, so agent scheduling fails by default. There is no stored job origin and no persistent outbox, so a pending job has no durable card in the originating chat/topic and the owner must discover it by listing jobs.

The authorization model itself is sound and must not be weakened: a job needs a verifiable human grant bound to the job definition and effective permissions, and prompt text, cwd, agent config, CLI flags, or caller-supplied identity are never a grant. This change keeps that boundary and makes activation happen where the request was made, instead of only in a private review flow.

## What Changes

- A direct scheduling request from the authorized user in their own Telegram message (natural-language scheduling command, `/cron add`, or `/cron once`) with default permissions — stored job with an empty MCP grant and `allow_memory_admin` false, and an effective profile no broader than `execute_safe` — is born active and approved. The authenticated update is the confirmation; the grant binds the stored definition and effective permissions, is recorded through the existing review/fingerprint/revision mechanism, is revalidated at dispatch, and what was stored is shown right after creation. It is not derived from message text, identity fields, or a stored origin flag. The CLI has no way to claim it. A `privileged` effective profile stays pending.
- A direct request whose stored job carries MCP servers or memory-admin (the stored request, not only the effective flag) stays pending until the owner taps "Ativar" in the originating chat/topic.
- Any agent- or CLI-created job always stays pending until the owner taps "Ativar", on a card posted by the daemon in the originating chat/topic. No private-chat trip or listing is required. Activation cards are limited to jobs created after this change by the agent/CLI; pending jobs from a Telegram request use their creation reply as the card (no second card), and pre-existing pending jobs and startup-registered scheduled agents get no card and are not mass-announced.
- Forwarded messages and content from documents or quoted messages do not count as a direct request and stay pending. The user's own transcribed voice message counts as direct.
- Creation confirmation is human-readable Portuguese in the same chat/topic: task, schedule, next run in the owner's profile timezone (falling back to UTC, with the timezone named), and delivery place, with Pausar/Detalhes/Excluir buttons for active jobs and Ativar/Detalhes/Excluir when pending. UUID and cron expression appear only under Detalhes. Only the job owner can use confirmation buttons; others get a short refusal. An unparseable, ambiguous, or past schedule creates no job and asks the user to rephrase. If automatic approval fails, the job stays pending with "Ativar" and the reply says so; it is never reported as active.
- Stored prompts preserve the user's case, accents, paths, and URLs.
- Tapping "Ativar" re-prepares the review from current state, so restart or token expiry is not a dead end. The card carries the effective permissions being approved and a fixed 16-hex digest; if the definition or permissions changed since the card was shown, the card is refreshed and another tap is required. A pending one-shot whose time has passed is not run by a late tap: the owner is told it expired and asked to reschedule. Expiry is enforced inside the approval transaction for every approval, including private review.
- In a group, Detalhes omits the full directory, sensitive path patterns, and the MCP configuration hash, and points to the private review for them; the activation card still names task, schedule, destination, profile/tool summary, MCP server names, and memory-admin, and states explicitly that the directory, sensitive path patterns, and MCP hash were withheld and are available in the private review (the grant still binds the withheld fields; full display is scoped to the private review). This applies to every group confirmation, card and detail, active or pending: if the job cannot be shown safely — task text over the display limit, hidden/control characters, or a prompt matching secret/sensitive-path patterns — task text is withheld, "Ativar" is not offered there when pending, and the owner is pointed to the private review. An active job stays active. Job detail offers Pausar/Excluir plus refresh/back/close for active jobs and Ativar/Excluir plus refresh/back/close for pending jobs (no Detalhes of itself; that button belongs to the confirmation/card).
- Only the job owner can use the buttons; other users get a short refusal. `/cron review` and `/cron revoke` in private chat keep working.
- The agent CLI accepts an optional topic identifier used only for placement, never as a grant. Cards go only to a chat/topic where the owner is authorized; otherwise they fall back to the owner's private chat, and if no authorized destination exists no card is sent and the failure is logged. Under `execute_safe`, only `aurelia cron add` and `aurelia cron once` are allowed, as single commands without shell composition and with no `$`, backtick, CR, LF, or NUL; `del`, `pause`, `resume`, and `list` stay blocked for the agent. When no daemon executable path is known, the prompt does not advertise the CLI.
- Activation cards are persisted as notified and survive restart. Strict exactly-once is not promised: a crash between the Telegram send and the record may duplicate a card, and a duplicate must be harmless.
- Pre-existing pending jobs are neither auto-approved nor mass-announced.

## Capabilities

### Modified Capabilities

- `cron-execution-authorization`: direct-request birth approval under default permissions, prompt fidelity, and agent/CLI scheduling that always stays pending.
- `cron-telegram-management`: in-topic creation confirmations and activation cards, group-safe detail display, and owner-only buttons, while review and revoke remain private-chat operations.

## Impact

- Telegram handlers and callbacks: `internal/telegram/` (creation confirmation, activation cards, detail rendering, owner checks).
- Cron storage and dispatch: `internal/cron/` (approval/fingerprint/revision reuse, persisted notified state, dispatch revalidation unchanged).
- CLI: `cmd/aurelia/cron_cli.go` (optional topic placement identifier, no grant claim).
- Pipeline prompt: `internal/pipeline/prompt_builder.go` (scheduling guidance consistent with the new CLI/bridge rules; drops `list`/`del`/`pause`/`resume` instructions).
- Bridge policy: `bridge/index.ts` (`execute_safe` allowance for single `aurelia cron add` / `aurelia cron once` commands).
- SQLite schema: `cron.db` (activation-card queue/outbox table only; no origin field — placement comes from the CLI flag validated at card time).

After delivery, the wiki decision page `decisions/cron-autorizacao-humana-vinculada.md` needs an update reflecting this change, on Igor's request.

## Out of Scope

- PI model self-configuration (letting Aurelia add/remove models in the PI SDK config, planned as a separate change).
- `/doctor` and planning mode.
- New scheduler features (new schedule syntax, triggers, or execution capabilities).