## Why

When `TranslateError` does not recognize a provider error, the default branch
interpolates the raw error text into the message sent to the user. That can
expose provider internals and sensitive request/session details. The raw text is
useful for diagnosis, but it belongs in the server log, not in the chat.

## What Changes

- Replace the raw interpolation in the `TranslateError` unknown/default branch
  with a generic, actionable message.
- Log the redacted raw error server-side before translating a non-retryable
  error.
- Keep the existing translated messages for known categories unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `runtime-operations`: add a requirement that translated user-facing errors do
  not expose the raw provider text.

## Impact

`internal/pipeline/error_classifier.go`, `internal/pipeline/query_execute.go`,
and their tests.
