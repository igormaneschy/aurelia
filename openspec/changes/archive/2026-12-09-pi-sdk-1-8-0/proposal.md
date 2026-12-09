## Why

The daemon's pinned PI SDK is 1.6.1, but the npm registry has 1.8.0 for both
`@earendil-works/pi-ai` and `@earendil-works/pi-coding-agent`. The Telegram
`/model` catalog is built from the SDK embedded in the daemon, so the 1.6.1
catalog is missing newer models and can still list models the provider no longer
accepts (for example `hy4-flash-free`).

## What Changes

- Move both PI SDK pins from 1.6.1 to 1.8.0: `bridge/package.json` and
  `internal/bridge/pi_sdk.go`.
- Reinstall bridge dependencies, typecheck, run the bridge tests, rebuild the
  embedded bundle, and run the Go bridge boundary tests.
- Refresh `docs/pi-sdk-api-validation.md` with the 1.8.0 evidence.
- Deploy and validate `/model` and a normal query.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. This is a dependency/tooling bump; the pinned-version contract (A1) is
version-agnostic and already requires the two pins to match.

## Impact

`bridge/package.json`, `bridge/package-lock.json`, `internal/bridge/pi_sdk.go`,
the embedded bridge bundles, `docs/pi-sdk-api-validation.md`, and the NAS
bridge `node_modules` on the next start.
