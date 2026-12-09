## Context

See `proposal.md`. `handleErrorEvent` classifies and logs `redacted`, but sends
that same string to `SendError`. `TranslateError` assumes provider/model
arguments, which this path does not have.

## Goals / Non-Goals

**Goals:**

- Keep the chat free of raw provider text for terminal bridge errors.
- Preserve category-specific guidance where it is safe.
- Keep the redacted raw detail in the journal/runlog.

**Non-Goals:**

- Changing bridge error routing or retry behavior.
- Changing how provider/model names are displayed elsewhere.
- Adding new error categories.

## Decisions

1. **Dedicated `SafeErrorMessage`.** Map `ClassifyError` to a fixed safe message;
   unknown errors use the generic processor message. Alternative: call
   `TranslateError` with empty provider/model; rejected because it produces
   awkward or misleading text and still needs a new safe fallback.
2. **Sanitize only the chat surface.** `handleErrorEvent` keeps `redacted` for
   `log.Printf`, `classifyBridgeErrorOutcome`, session markers, and the runlog;
   only `SendError` receives `SafeErrorMessage`. Alternative: sanitize before
   logging; rejected because it would hide diagnosis.
3. **Known categories keep guidance.** A safe message per category preserves the
   actionable auth/model/context/transport hints without the raw payload.

## Risks / Trade-offs

- [Terminal error loses exact detail] → the journal and runlog retain the redacted
  raw text, and the user gets a stable next action.
- [A known category message is less specific than a bridge-provided message] →
  safer default; future categories can extend the mapping.
