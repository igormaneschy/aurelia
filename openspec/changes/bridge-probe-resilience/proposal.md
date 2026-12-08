## Why

`Ping` uses `ExecuteSync`, which acquires an ordinary request stream. With
`maxActiveRequestStreams` (32) occupied, liveness probes fail with "too many
active request streams" even though the bridge process is healthy. That can
mark a session suspect or report the daemon offline under load (AUR-040).

## What Changes

- Reserve one dedicated probe stream slot for `ping`, separate from ordinary
  request streams and from the cancel control slot.
- Let `Ping` succeed when all ordinary streams are occupied.
- Keep ordinary requests rejected at the cap and keep cancellation available.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `pi-sdk-bridge`: add a requirement that liveness probes survive ordinary
  stream saturation.

## Impact

`internal/bridge/bridge.go`, `internal/bridge/event_buffer.go`, bridge tests.
