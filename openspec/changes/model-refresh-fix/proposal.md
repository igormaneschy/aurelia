## Why

The Telegram `/model` menu opens, but its "🔄 Atualizar modelos" button can fail
silently. The initial menu load uses a 30s budget while the refresh callback uses
15s, and the callback edits the original message even though the code comment says
it should send a new message. A stale callback message can therefore swallow the
result, and the refresh error is not logged.

## What Changes

- Use one 30s catalog timeout for the initial menu, the refresh callback,
  `/model refresh`, and `lista modelos`.
- Send the refresh result as a new message instead of editing the callback
  message.
- Log refresh failures and menu-send failures; fall back to a text message when
  the new menu cannot be sent.

## Capabilities

### New Capabilities

- `telegram-model-catalog`: explicit model catalog refresh behavior in the
  Telegram surface.

### Modified Capabilities

None.

## Impact

`internal/telegram/bot_middleware.go`, `internal/telegram/commands.go`,
Telegram model security tests.
