## Why

A terminal bridge error still sends the raw provider text to the chat. On
2026-12-09 a 400 response with `reasoning_details` and a bearer-like payload was
displayed verbatim, even after AUR-039 sanitized the classifier fallback. The
raw text belongs in the journal, not in the user message.

## What Changes

- Add `SafeErrorMessage(raw)`, which maps known categories to a safe actionable
  message and uses a generic fallback for unknown errors.
- Send that message from `handleErrorEvent` instead of the redacted raw text.
- Keep the redacted raw error in the server log, classification, and runlog.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `runtime-operations`: extend the user-facing error guarantee to terminal
  bridge errors.

## Impact

`internal/pipeline/error_classifier.go`,
`internal/pipeline/turn_lifecycle.go`, and pipeline tests.
