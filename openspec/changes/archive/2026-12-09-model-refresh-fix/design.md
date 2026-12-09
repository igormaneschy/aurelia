## Context

See `proposal.md`. `handleModelCommand` uses a 30s timeout; the refresh
callback and the text refresh/list commands use 15s. The bridge's
`list-models` refresh has its own 15s network abort, so a 15s caller budget can
cancel at the same instant. `refreshModelsFromCallback` also calls
`sendProviderMenuMessage(..., true, ...)`, editing the callback message despite
the comment saying it sends a new one.

## Goals / Non-Goals

**Goals:**

- Make the explicit refresh reliably visible in Telegram.
- Give the bridge refresh enough headroom to return its partial catalog.
- Keep the initial menu, callback, and text commands aligned.

**Non-Goals:**

- Changing the bridge model refresh algorithm or provider catalog.
- Changing the model selection callbacks other than the refresh result delivery.
- Adding new model sources.

## Decisions

1. **One 30s catalog timeout.** Add `modelCatalogTimeout` and use it for the
   initial menu, refresh callback, `/model refresh`, and `lista modelos`.
   Alternative: keep 15s; rejected because it races the bridge's own 15s abort.
2. **Send a new message on refresh success.** Use
   `sendProviderMenuMessage(c, false, prefix)`; if the send fails, log and fall
   back to a plain text message. Alternative: edit the callback message; rejected
   because stale/deleted callbacks swallow the result.
3. **Log failures.** `refreshModelsFromCallback` logs `getModels` and send
   failures so the journal explains a silent button.

## Risks / Trade-offs

- [A refresh can take up to 30s] → the callback is acknowledged immediately and
  the result arrives as a new message.
- [The new menu duplicates the old one] → the prefix includes the refresh time,
  so the update is visible and not an edit error.
