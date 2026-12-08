## Context

See `proposal.md`. `aggregateStreamBudget` currently tracks ordinary and
control streams; `Execute` classifies only `cancel` as control. `Ping` goes
through the ordinary path. `requestStream.close` releases the slot according to
a single `controlStream` boolean.

## Goals / Non-Goals

**Goals:**

- Keep liveness probes working at the ordinary stream cap.
- Preserve the ordinary cap and the dedicated cancel slot.
- Keep the change local to the bridge budget/stream classification.

**Non-Goals:**

- Changing the maximum number of ordinary streams.
- Reserving slots for other metadata commands such as session history/stats.
- Changing the bridge wire protocol.

## Decisions

1. **Dedicated probe slot.** Add `probeActive` to `aggregateStreamBudget` with a
   one-slot limit, and a `streamKindProbe` kind so `requestStream.close`
   releases the probe slot. Alternative: classify `ping` as control; rejected
   because a hung ping could block `CancelRequest`.
2. **Classify only `ping`.** `Execute` selects the probe slot when
   `req.Command == "ping"`; other commands keep their current behavior.
   Alternative: increase the ordinary cap; rejected because it does not remove
   the competition with saturated streams.
3. **One probe at a time.** A second concurrent ping is rejected while a probe
   is in flight; liveness callers already use timeouts and a single ping is
   short-lived. This keeps the reserved footprint bounded.

## Risks / Trade-offs

- [A stuck ping blocks another probe] → probe callers use contexts/timeouts; the
  cancel slot and ordinary streams remain independent.
- [Budget accounting drift] → release is tied to the stream kind and covered by
  the saturated-cap test plus existing stream lifecycle tests.
