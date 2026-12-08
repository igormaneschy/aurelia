## Why

Three remaining AUR items from the 2026-11 review affect runtime reliability:
the bridge event proxy can leave goroutines blocked when a source channel never
closes or a consumer stops reading (AUR-033); config writes are not atomic and
`Load` may rewrite the file during normalization (AUR-037); and structured
logging is initialized only after bootstrap has already emitted logs, while the
dedup writer is a no-op (AUR-038).

## What Changes

- Make the bridge event proxy and its error-drain path context-aware so they exit
  when the query context is cancelled instead of blocking on a source or output
  channel forever.
- Write the app config through a temporary file in the same directory followed by
  an atomic rename, preserving 0600, and verify that `Load` does not rewrite an
  already normalized file.
- Initialize structured logging immediately after config load, before the rest of
  bootstrap, and route legacy `log` output through the configured slog handler.
  Remove the no-op dedup wrapper.

## Capabilities

### New Capabilities

- `runtime-operations`: reliability of bridge event proxies, atomic config
  persistence, and startup logging.

### Modified Capabilities

None.

## Impact

`internal/pipeline/query_execute.go`, `internal/config/config.go`,
`internal/observability/logger.go`, `cmd/aurelia/app.go`,
`cmd/aurelia/main.go`, and their tests.
