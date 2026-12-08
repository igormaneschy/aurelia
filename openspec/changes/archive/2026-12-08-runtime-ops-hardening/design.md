## Context

See `proposal.md` for motivation. The pipeline proxies bridge events through a
buffered output channel and a background goroutine; the error path starts a
separate drain goroutine. Neither observes the query context (AUR-033). The app
config is written with `os.WriteFile` and `Load` may rewrite it after
normalization (AUR-037). `bootstrapApp` emits legacy `log` lines before
`main` calls `InitLogger`, and `dedupWriter` is a pass-through (AUR-038).

## Goals / Non-Goals

**Goals:**

- Stop proxy and drain goroutines on query cancellation.
- Make config writes atomic and avoid rewrites of normalized files.
- Initialize structured logging before bootstrap logs and route legacy `log`
  output through the configured handler.

**Non-Goals:**

- Changing the bridge event protocol or channel buffer sizes.
- Changing config schema, normalization rules, or secret handling.
- Reclassifying every legacy log line by level; legacy lines are emitted at info
  with a `component=legacy_log` attribute.

## Decisions

1. **Context-aware proxy and drain.** `proxyChannel` receives the query context
   and selects on `ctx.Done()` both while waiting for source events and while
   sending to the output. `drainChannel` does the same. This guarantees exit even
   if the source never closes or the consumer stops reading. Alternative: rely on
   the bridge closing the source; rejected because a stuck producer would leak a
   goroutine for the process lifetime.

2. **Atomic config write.** `writeConfigFile` creates a temp file in the target
   directory with `os.CreateTemp`, sets 0600, writes, syncs, closes, and renames
   over the destination. The temp file is removed on any failure. `Load` keeps
   the existing `sameFileConfig` gate, so a normalized file is not rewritten;
   a test pins the mtime. Alternative: write in place; rejected because a crash or
   concurrent reader can observe a truncated JSON.

3. **Logger before bootstrap logs.** `bootstrapApp` calls `InitLogger` right
   after `config.Load` and before `setProviderEnv`/dependency/bridge logs; the
   call in `main` is removed. `InitLogger` routes the standard `log` package
   through a writer that emits `component=legacy_log` at info through the
   configured slog handler and clears the legacy timestamp flags. Alternative:
   leave legacy lines plain; rejected because JSON mode would remain mixed and the
   no-op dedup wrapper would keep giving a false guarantee.

4. **Pre-config logs remain default.** Logs emitted before the config file is
   read cannot know the configured format; they use the process defaults. This is
   a documented boundary, not a target of this change.

## Risks / Trade-offs

- [Legacy log lines lose their original level] → they keep the original text and
  gain `component=legacy_log`; critical startup failures still exit with
  `log.Fatalf`.
- [Temp file permissions] → `os.CreateTemp` creates 0600 and the code sets it
  explicitly; the temp is in the same directory so rename is atomic.
- [Proxy closes the output while a consumer is reading] → closing a channel is
  safe for receivers; buffered events already written remain readable.
- [Config rewrite still happens when normalization changes a compared field] →
  that is a real migration, now atomic.

## Migration Plan

No schema or config format change. Deploy replaces the binary; the first config
write uses the atomic path. Rollback is safe because the file remains valid JSON.
