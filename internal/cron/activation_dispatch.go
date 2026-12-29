package cron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

// Activation-card dispatch. The daemon polls only the outbox table
// (activation_cards.go). This core owns destination policy, the order of
// side effects and the retry bookkeeping; the Telegram adapter owns
// rendering and transport and reaches the core only through the interfaces
// below, so the core is testable without Telegram.

// ErrCardDestinationGone wraps a sender error that is permanent for the
// destination it was sent to: the thread or chat no longer exists, or the
// bot was removed or blocked there.
var ErrCardDestinationGone = errors.New("activation card destination is gone")

const (
	// cardPollLimit caps the cards handled per poll so a backlog cannot
	// stall the scheduler cycle.
	cardPollLimit = 5
	// cardSendTimeout bounds one card send.
	cardSendTimeout = 10 * time.Second
)

// CardStore is the outbox and job access the dispatcher needs.
type CardStore interface {
	ListDueActivationCards(ctx context.Context, now time.Time, limit int) ([]ActivationCard, error)
	GetJob(ctx context.Context, jobID string) (*CronJob, error)
	UpdateJobDeliveryTarget(ctx context.Context, owner, jobID string, chatID int64, threadID int) error
	MarkActivationCardSent(ctx context.Context, jobID string, sentAt time.Time) error
	RecordActivationCardAttempt(ctx context.Context, jobID string, now time.Time) error
}

// CardReviews prepares the presentation digest; ApprovalReviews satisfies it.
type CardReviews interface {
	ReviewDigest(ctx context.Context, jobID, owner string) (*ApprovalReview, error)
}

// CardPolicy decides which chats may receive cards.
type CardPolicy interface {
	OwnerAllowed(ownerID int64) bool
	GroupAllowed(chatID int64) bool
}

// CardClock supplies the dispatcher's notion of now.
type CardClock interface{ Now() time.Time }

// CardSender presents one card. A permanent destination failure wraps
// ErrCardDestinationGone; any other error is transient.
type CardSender interface {
	SendCard(ctx context.Context, msg CardMessage) error
}

// CardMessage is one card to present. ChatID and ThreadID are the
// destination the job's target names when the card is sent.
type CardMessage struct {
	Job      CronJob
	Review   *ApprovalReview
	OwnerID  int64
	ChatID   int64
	ThreadID int
	Fallback bool // the target moved away from the job's chat to the owner's private chat
	Expired  bool // one-shot whose run time has been reached
}

// CardPorts are the dispatcher's collaborators.
type CardPorts struct {
	Store   CardStore
	Reviews CardReviews
	Sender  CardSender
	Policy  CardPolicy
	Clock   CardClock
}

// ActivationCardDispatcher posts activation cards for pending jobs queued by
// the CLI. Polls never overlap: Run waits for each poll before the next tick.
type ActivationCardDispatcher struct {
	ports       CardPorts
	sendTimeout time.Duration
}

// NewActivationCardDispatcher builds a dispatcher over the given ports.
func NewActivationCardDispatcher(ports CardPorts) *ActivationCardDispatcher {
	return &ActivationCardDispatcher{ports: ports, sendTimeout: cardSendTimeout}
}

// Run polls every interval until ctx ends.
func (d *ActivationCardDispatcher) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := d.PollOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("activation card poll failed", "error", err)
			}
		}
	}
}

// PollOnce handles up to cardPollLimit due cards. A panic is recovered and
// returned as an error so one bad card cannot take the daemon down.
func (d *ActivationCardDispatcher) PollOnce(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("activation card poll panic: %v", r)
		}
	}()
	cards, err := d.ports.Store.ListDueActivationCards(ctx, d.ports.Clock.Now(), cardPollLimit)
	if err != nil {
		return fmt.Errorf("list due activation cards: %w", err)
	}
	for _, card := range cards {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d.dispatchCard(ctx, card)
	}
	return nil
}

// dispatchCard handles one due card. A row whose job is gone or approved is
// retired at once so it stops occupying a poll slot. Every other outcome
// except a successful send leaves the card due for a bounded retry.
func (d *ActivationCardDispatcher) dispatchCard(ctx context.Context, card ActivationCard) {
	job, err := d.ports.Store.GetJob(ctx, card.JobID)
	if err != nil {
		d.failCard(ctx, card, "load job", err)
		return
	}
	if job == nil || job.ApprovalRecorded {
		d.retireCard(ctx, card)
		return
	}
	ownerID, err := strconv.ParseInt(job.OwnerUserID, 10, 64)
	if err != nil {
		d.failCard(ctx, card, "owner id is not numeric", err)
		return
	}
	if !d.ports.Policy.OwnerAllowed(ownerID) {
		d.failCard(ctx, card, "owner is not an allowed user; no card can be sent", nil)
		return
	}
	d.present(ctx, card, *job, d.destinationFor(*job, ownerID))
}

// cardDestination is where a card goes for one owner. move persists the
// job's target at chatID/threadID before the card is presented; fallback marks
// a move away from the job's own chat.
type cardDestination struct {
	ownerID  int64
	chatID   int64
	threadID int
	move     bool
	fallback bool
}

// destinationFor keeps the job's own chat and thread when that chat is an
// allowed group. An internal job (target 0) keeps its target and its card goes
// to the owner's private chat. The owner's own private chat is forced to
// thread 0. Any other chat moves delivery to the owner's private chat.
func (d *ActivationCardDispatcher) destinationFor(job CronJob, ownerID int64) cardDestination {
	return cardDestinationFor(d.ports.Policy, job, ownerID)
}

// cardDestinationFor is the destination policy shared by activation cards and approval notices.
func cardDestinationFor(policy CardPolicy, job CronJob, ownerID int64) cardDestination {
	switch {
	case job.TargetChatID == 0:
		return cardDestination{ownerID: ownerID, chatID: ownerID}
	case job.TargetChatID == ownerID:
		return cardDestination{ownerID: ownerID, chatID: ownerID, move: job.TargetThreadID != 0}
	case policy.GroupAllowed(job.TargetChatID):
		return cardDestination{ownerID: ownerID, chatID: job.TargetChatID, threadID: job.TargetThreadID}
	default:
		return cardDestination{ownerID: ownerID, chatID: ownerID, move: true, fallback: true}
	}
}

// present runs the card's side effects in crash-safe order: persist a moved
// target, prepare the digest for that target, send, then mark sent. A crash
// after the move leaves the target at the chat the card will name; a crash
// after the send leaves the card due, so a duplicate is the worst outcome.
func (d *ActivationCardDispatcher) present(ctx context.Context, card ActivationCard, job CronJob, dest cardDestination) {
	if dest.move {
		if err := d.ports.Store.UpdateJobDeliveryTarget(ctx, job.OwnerUserID, job.ID, dest.chatID, dest.threadID); err != nil {
			d.failCard(ctx, card, "move delivery target", err)
			return
		}
		job.TargetChatID, job.TargetThreadID = dest.chatID, dest.threadID
	}
	review, err := d.ports.Reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		d.failCard(ctx, card, "review digest", err)
		return
	}
	// Recheck just before sending: an approval or delete since the poll must
	// not produce a card for a job that no longer awaits activation.
	fresh, err := d.ports.Store.GetJob(ctx, job.ID)
	if err != nil {
		d.failCard(ctx, card, "recheck job", err)
		return
	}
	if fresh == nil || fresh.ApprovalRecorded {
		d.retireCard(ctx, card)
		return
	}
	msg := CardMessage{Job: job, Review: review, OwnerID: dest.ownerID, ChatID: dest.chatID,
		ThreadID: dest.threadID, Fallback: dest.fallback, Expired: oneShotRunAtReached(job, d.ports.Clock.Now())}
	d.settle(ctx, card, dest, msg)
}

// settle sends one card and records the outcome. A permanent destination error
// falls back once to the owner's private chat; the fallback's own gone error is
// a recorded attempt.
func (d *ActivationCardDispatcher) settle(ctx context.Context, card ActivationCard, dest cardDestination, msg CardMessage) {
	sendCtx, cancel := context.WithTimeout(ctx, d.sendTimeout)
	err := d.ports.Sender.SendCard(sendCtx, msg)
	cancel()
	switch {
	case err == nil:
		if markErr := d.ports.Store.MarkActivationCardSent(ctx, msg.Job.ID, d.ports.Clock.Now()); markErr != nil {
			slog.Warn("activation card sent but not marked; a duplicate may follow", "job_id", msg.Job.ID, "error", markErr)
		}
	case errors.Is(err, ErrCardDestinationGone) && dest.chatID != dest.ownerID:
		slog.Warn("activation card destination gone; falling back to the owner's private chat", "job_id", msg.Job.ID)
		d.present(ctx, card, msg.Job, cardDestination{ownerID: dest.ownerID, chatID: dest.ownerID, move: true, fallback: true})
	default:
		d.failCard(ctx, card, "send", err)
	}
}

// retireCard drops a due row whose job no longer needs a card. Marking it
// sent is the retirement: the row leaves the due queue.
func (d *ActivationCardDispatcher) retireCard(ctx context.Context, card ActivationCard) {
	if err := d.ports.Store.MarkActivationCardSent(ctx, card.JobID, d.ports.Clock.Now()); err != nil {
		slog.Warn("retire activation card failed", "job_id", card.JobID, "error", err)
	}
}

// failCard records one failed attempt. The card retries with backoff until
// MaxActivationCardAttempts; the job stays pending and visible in /cron.
func (d *ActivationCardDispatcher) failCard(ctx context.Context, card ActivationCard, reason string, err error) {
	attempt := card.Attempts + 1
	if attempt >= MaxActivationCardAttempts {
		slog.Error("activation card attempts exhausted; job stays pending and visible in /cron", "job_id", card.JobID, "reason", reason, "attempts", attempt, "error", err)
	} else {
		slog.Warn("activation card not sent; will retry", "job_id", card.JobID, "reason", reason, "attempt", attempt, "error", err)
	}
	if recErr := d.ports.Store.RecordActivationCardAttempt(ctx, card.JobID, d.ports.Clock.Now()); recErr != nil {
		slog.Warn("record activation card attempt failed", "job_id", card.JobID, "error", recErr)
	}
}
