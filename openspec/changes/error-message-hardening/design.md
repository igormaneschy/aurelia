## Context

See `proposal.md`. `TranslateError` is called from `query_execute.go` for
non-retryable errors; the default branch currently appends `raw` to the user
message. The terminal bridge-error path in `turn_lifecycle.go` is a separate
channel and is out of scope for this change.

## Goals / Non-Goals

**Goals:**

- Remove raw provider text from the classifier's user-facing fallback.
- Preserve diagnostic detail in the server log with secret redaction.
- Keep known-category messages unchanged.

**Non-Goals:**

- Changing `handleErrorEvent` or the terminal bridge-error surface.
- Changing error categories or retry policy.

## Decisions

1. **Generic fallback.** The default `TranslatedError.Message` becomes a short
   generic message with the existing suggestion to start a new conversation or
   change model. Alternative: truncate the raw text; rejected because internal
   identifiers and request details would still leak.
2. **Log before translate.** `query_execute.go` logs `redactSecrets(raw)` with a
   provider error prefix before calling `TranslateError`. Alternative: log inside
   `TranslateError`; rejected because the classifier stays a pure function.

## Risks / Trade-offs

- [Users lose exact error text] → the server log keeps the redacted text for
  diagnosis, and the message still suggests the next steps.
- [Secret redaction is best-effort] → existing `redactSecrets` behavior is reused;
  this change does not broaden logging.
