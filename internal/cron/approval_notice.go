package cron

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

// Approval-invalidation notices: the store queues one notice per outstanding invalidation; this
// dispatcher delivers it on its own poll, so a slow or failing send never delays due jobs.

const (
	approvalNoticeBackoffBase = time.Minute
	approvalNoticeBackoffCap  = time.Hour
	// approvalNoticeGroupAttempts failed sends to a group before the owner's private chat is used.
	approvalNoticeGroupAttempts = 3
	approvalNoticePollLimit     = 5
	approvalNoticeSendTimeout   = 10 * time.Second
)

// approvalNoticeMarkTimeout bounds the write that records a successful send.
const approvalNoticeMarkTimeout = 5 * time.Second

// ApprovalNotice is one message for a job owner: no prompt, cwd, MCP configuration or error.
type ApprovalNotice struct {
	JobID    string
	ChatID   int64
	ThreadID int
	Text     string
}

// ApprovalNoticeSender posts one notice to Telegram.
type ApprovalNoticeSender interface {
	SendApprovalNotice(ctx context.Context, n ApprovalNotice) error
}

// ApprovalNoticeDue is an unsent notice that may be attempted now.
type ApprovalNoticeDue struct {
	JobID    string
	Attempts int
}

// ApprovalNoticeStore is the notice outbox and job access the dispatcher needs.
type ApprovalNoticeStore interface {
	ListDueApprovalNotices(ctx context.Context, now time.Time, limit int) ([]ApprovalNoticeDue, error)
	GetJob(ctx context.Context, jobID string) (*CronJob, error)
	MarkApprovalNoticeSent(ctx context.Context, jobID string, sentAt time.Time) error
	RecordApprovalNoticeAttempt(ctx context.Context, jobID string, attempts int, nextAt time.Time) error
}

// ApprovalNoticeDispatcher delivers queued approval notices.
type ApprovalNoticeDispatcher struct {
	store  ApprovalNoticeStore
	sender ApprovalNoticeSender
	policy CardPolicy
	clock  CardClock
}

// NewApprovalNoticeDispatcher builds a dispatcher over the given ports.
func NewApprovalNoticeDispatcher(store ApprovalNoticeStore, sender ApprovalNoticeSender, policy CardPolicy, clock CardClock) *ApprovalNoticeDispatcher {
	return &ApprovalNoticeDispatcher{store: store, sender: sender, policy: policy, clock: clock}
}

// Run polls every interval until ctx ends.
func (d *ApprovalNoticeDispatcher) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := d.PollOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("approval notice poll failed", "error", err)
			}
		}
	}
}

// PollOnce delivers up to approvalNoticePollLimit due notices. A panic is returned as an error.
func (d *ApprovalNoticeDispatcher) PollOnce(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("approval notice poll panic: %v", r)
		}
	}()
	due, err := d.store.ListDueApprovalNotices(ctx, d.clock.Now(), approvalNoticePollLimit)
	if err != nil {
		return fmt.Errorf("list due approval notices: %w", err)
	}
	for _, n := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d.deliver(ctx, n)
	}
	return nil
}

// deliver sends one notice to the job's destination; after repeated group failures, to the owner.
func (d *ApprovalNoticeDispatcher) deliver(ctx context.Context, due ApprovalNoticeDue) {
	now := d.clock.Now()
	job, err := d.store.GetJob(ctx, due.JobID)
	if err != nil {
		d.fail(ctx, due, now, "load job", err)
		return
	}
	if job == nil {
		d.markSent(ctx, due.JobID, now)
		return
	}
	ownerID, err := strconv.ParseInt(job.OwnerUserID, 10, 64)
	if err != nil {
		d.fail(ctx, due, now, "owner id is not numeric", err)
		return
	}
	dest := cardDestinationFor(d.policy, *job, ownerID)
	if due.Attempts >= approvalNoticeGroupAttempts {
		dest = cardDestination{ownerID: ownerID, chatID: ownerID}
	}
	sendCtx, cancel := context.WithTimeout(ctx, approvalNoticeSendTimeout)
	err = d.sender.SendApprovalNotice(sendCtx, ApprovalNotice{
		JobID: job.ID, ChatID: dest.chatID, ThreadID: dest.threadID, Text: approvalNoticeText(*job, now),
	})
	cancel()
	if err != nil {
		d.fail(ctx, due, now, "send", err)
		return
	}
	d.markSent(ctx, job.ID, now)
}

// markSent records a successful send on a context detached from the poll's cancellation, so a
// shutdown during the send still records it. Delivery is at least once: a success that arrives after
// the timeout can be sent again.
func (d *ApprovalNoticeDispatcher) markSent(ctx context.Context, jobID string, now time.Time) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), approvalNoticeMarkTimeout)
	defer cancel()
	if err := d.store.MarkApprovalNoticeSent(saveCtx, jobID, now); err != nil {
		slog.Error("mark approval notice sent failed", "job_id", jobID, "error", err)
	}
}

// fail records one failed attempt. Notices are never dropped: the retry waits a doubling backoff.
func (d *ApprovalNoticeDispatcher) fail(ctx context.Context, due ApprovalNoticeDue, now time.Time, reason string, err error) {
	attempts := due.Attempts + 1
	delay := approvalNoticeBackoff(due.Attempts)
	// Log the first failure and each capped retry, not every poll.
	if attempts == 1 || delay == approvalNoticeBackoffCap {
		slog.Warn("approval notice not sent; will retry", "job_id", due.JobID, "reason", reason, "attempt", attempts, "error", err)
	}
	if rerr := d.store.RecordApprovalNoticeAttempt(ctx, due.JobID, attempts, now.Add(delay)); rerr != nil {
		slog.Error("record approval notice attempt failed", "job_id", due.JobID, "error", rerr)
	}
}

// approvalNoticeBackoff doubles from the base and stops at the cap; it never shifts past the cap.
func approvalNoticeBackoff(attempts int) time.Duration {
	delay := approvalNoticeBackoffBase
	for i := 0; i < attempts && delay < approvalNoticeBackoffCap; i++ {
		delay *= 2
	}
	if delay > approvalNoticeBackoffCap {
		return approvalNoticeBackoffCap
	}
	return delay
}

// approvalNoticeText names the job and the next step. A one-shot whose run time has passed cannot be
// approved again, so it must be recreated.
func approvalNoticeText(job CronJob, now time.Time) string {
	if oneShotRunAtReached(job, now) {
		return fmt.Sprintf("Aurelia não executou o job %s: a aprovação dele deixou de valer e o horário único já passou, então ele não pode ser ativado de novo. Crie outro agendamento com /cron once.", job.ID)
	}
	return fmt.Sprintf("Aurelia não executou o job %s: a aprovação dele deixou de valer. Para revisar, abra /cron na conversa privada comigo, escolha o job e toque em Revisar.", job.ID)
}
