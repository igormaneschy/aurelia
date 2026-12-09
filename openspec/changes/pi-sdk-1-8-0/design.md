## Context

See `proposal.md`. The repo has `scripts/sync-pi-sdk.sh`, which updates both
pins, runs `npm install`, `tsc --noEmit`, the bridge tests, `make bridge` and the
Go bridge tests. It never commits or bumps the Aurelia version. The npm registry
reports 1.8.0 as the latest for both SDK packages.

## Goals / Non-Goals

**Goals:**

- Pin and validate the available 1.8.0 SDK.
- Keep the two pin declarations and the lockfile coherent.
- Refresh the model catalog used by `/model`.

**Non-Goals:**

- Following the locally installed PI CLI version; the daemon's SDK is an npm
  dependency, not the Mac CLI.
- Changing Aurelia's model selection or catalog filtering logic.
- Pinning a version other than the npm latest without a separate decision.

## Decisions

1. **Use the npm latest 1.8.0.** The registry is authoritative for the daemon's
   dependency; the local PI CLI may be a different product/version.
2. **Use the existing sync script with an explicit version.**
   `scripts/sync-pi-sdk.sh --version 1.8.0` writes both pins and runs the full
   bridge validation. Alternative: hand-edit the pins; rejected because it skips
   the API surface and bundle checks.
3. **Rollback is a pin revert.** If the bridge fails validation, revert the pin
   and redeploy 1.6.1; the daemon's `EnsureBridge` will reinstall the previous
   tree on the next start.

## Risks / Trade-offs

- [PI SDK 1.8.0 changes an API the bridge imports] → `sdk-surface.test.ts` and
  `tsc --noEmit` fail before deploy; fix the bridge or stay on 1.6.1.
- [First daemon start after deploy reinstalls node_modules] → the bridge may be
  cold for ~30s; verify `/model` after it settles.
- [Catalog still differs from provider entitlement] → the SDK bump fixes the
  catalog source; a provider-specific entitlement mismatch remains a provider
  concern.
