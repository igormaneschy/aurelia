## Owner

- `internal/cron`: detection (definition trigger, `discardMismatchedApproval`, `revokeApprovedCwdGrant`), the queue and delivery.
- `internal/telegram`: only the plain-text sender (`cronNoticeSender`).

## Detection

A row in `cron_approval_notices` is written only after an approval the job held was removed:

- Definition edit: the trigger `cron_job_definition_invalidates_approval` removes the approval and queues the notice in one statement, only if an approval existed. If the notice cannot be written, the statement fails, so the edit aborts and the old definition keeps its approval. Nothing runs with the new definition under the old approval.
- Policy change: `discardMismatchedApproval` runs its single DELETE, as before. When a row was deleted it calls `queueApprovalNotice`.
- Definitive cwd failure: `revokeApprovedCwdGrant` runs its single DELETE, then `queueApprovalNotice` when a row was deleted.
- No approval row (never approved, or revoked by the owner): nothing is queued. The store cannot tell these apart and does not need to.
- Transient cwd failure: the approval is untouched; nothing is queued.

`queueApprovalNotice` runs after the removal has committed and never undoes it. On failure it logs the job id and returns nothing. Accepted cost: a database failure or a crash between the removal and the notice loses the notice. The approval is still gone, so the job waits for a new review.

A saved approval deletes the notice row in its transaction, so a re-approval cancels a pending notice.

## Re-arming

Inserts use `ON CONFLICT DO UPDATE ... WHERE sent_at IS NOT NULL`. A row that was already sent belongs to an earlier invalidation, so a new invalidation re-arms it. A pending row keeps its backoff. The trigger uses the same rule.

## Delivery

- Selection: unsent rows whose job is active and due (`active = 1`, `next_run_at <= now`, the scheduler's due form), whose backoff has elapsed, and whose job holds no approval row. The approval check stops a leftover row from notifying a job that can run, for example after a downgrade that did not clear notices.
- Inactive jobs are excluded in SQL, so they cannot fill the batch limit.
- Dedicated poller on the card cadence, not the scheduler. Send timeout 10 s. `recover` on the poll.
- Backoff: 1 min doubling, capped at 1 h. The function stops at the cap before it shifts, so it cannot overflow.
- No give-up: a row leaves the queue only when sent, re-approved (row deleted), or deleted with its job.
- Destination: `cardDestinationFor`, the same rule as activation cards. After three failed attempts, the owner's private chat.
- Sent state: recorded on a context detached from the poll's cancellation, with a 5 s timeout. Delivery is at least once: a success whose record fails or runs past the timeout can be sent again.

## Cleanup

- Job delete: trigger `cron_approval_notice_cleanup_on_job_delete`, next to the approval cleanup. Foreign keys are off in this store, so there is no cascade.
- The table is created in the main schema, before any trigger or backfill.

## Activation cards

Cards are created only at job creation. Approval deletes the card in the same transaction. A job holds a card (pending, no approval) or a notice (approved, then invalidated), never both. Covered by a test.

## Cwd backfill

`backfillCronJobCwd` runs on every open, but it writes only to jobs with an empty cwd and an extractable `Set cwd to` prompt. If such a job was approved, its approval falls to the existing definition trigger and the notice follows the normal rule.

## Limits

- Downgrade: an older binary restores the old trigger on open, so definition-change notices stop until the new binary opens the database again. A leftover row from that period does not notify while the job has an approval.
- Lost notice: a failed notice write, or a crash between the removal and the write, loses the notice; the removal is kept.
- Overdue recurring job approved hours later: it runs once at the next tick (within 15 s). Missed runs are not replayed; the next run is computed from the finish time.
- Pending notices wait while the job is inactive.
- Group review: the group button reads "Revisar no privado"; the notice text names the private chat, where the owner's job list shows "Revisar" for every job the owner owns.

## Open

- Shutdown: the notice poller is not waited on at shutdown, unlike the card poller. Waiting needs a new field on `app` and a second channel; left for later.
- Live Telegram validation in a group and a private chat: after the deploy.
