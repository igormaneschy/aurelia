package cron

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MaxActivationCardAttempts bounds how many times a card may be retried
// before the outbox row stops being due. The row is kept for inspection;
// it simply leaves the due queue.
const MaxActivationCardAttempts = 3

// activationCardBackoffBase is the delay before the first retry; each
// subsequent retry doubles it.
const activationCardBackoffBase = time.Minute

// ActivationCard is one queued activation card for a pending cron job.
// It confers no authority: it only schedules presentation of the card.
type ActivationCard struct {
	JobID         string
	CreatedAt     time.Time
	SentAt        *time.Time
	Attempts      int
	NextAttemptAt *time.Time
}

// CreateJobWithActivationCard inserts the job and its activation-card
// outbox row in one transaction. A failure on either insert rolls back
// both, so a job never exists without its card (or a card without its job).
func (s *SQLiteCronStore) CreateJobWithActivationCard(ctx context.Context, job CronJob) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cron job with activation card: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertJobTx(ctx, tx, job); err != nil {
		return err
	}
	if err := insertActivationCardTx(ctx, tx, job); err != nil {
		return err
	}
	return tx.Commit()
}

// ListDueActivationCards returns unsent cards whose retry delay has
// elapsed and that have not exhausted MaxActivationCardAttempts, oldest first.
func (s *SQLiteCronStore) ListDueActivationCards(ctx context.Context, now time.Time, limit int) ([]ActivationCard, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT job_id, created_at, sent_at, attempts, next_attempt_at
		FROM cron_activation_cards
		WHERE sent_at IS NULL AND attempts < ?
		  AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		ORDER BY created_at ASC, job_id ASC
		LIMIT ?`, MaxActivationCardAttempts, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list due activation cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var cards []ActivationCard
	for rows.Next() {
		var card ActivationCard
		var sentAt, nextAttemptAt *time.Time
		if err := rows.Scan(&card.JobID, &card.CreatedAt, &sentAt, &card.Attempts, &nextAttemptAt); err != nil {
			return nil, fmt.Errorf("scan activation card: %w", err)
		}
		card.SentAt, card.NextAttemptAt = sentAt, nextAttemptAt
		cards = append(cards, card)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate activation cards: %w", err)
	}
	return cards, nil
}

// MarkActivationCardSent records a successful send. Idempotent: marking an
// already-sent card again is a no-op so duplicate dispatcher polls are harmless.
func (s *SQLiteCronStore) MarkActivationCardSent(ctx context.Context, jobID string, sentAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE cron_activation_cards SET sent_at = ?
		WHERE job_id = ? AND sent_at IS NULL`, sentAt.UTC(), jobID)
	if err != nil {
		return fmt.Errorf("mark activation card sent for job %q: %w", jobID, err)
	}
	return nil
}

// RecordActivationCardAttempt records a failed send, incrementing the
// attempt count and backing off before the next try. It refuses to record
// attempts past MaxActivationCardAttempts. A retired card — sent, approved,
// or deleted — makes the record a no-op: a stale dispatcher poll must not
// resurrect or fail on a card the queue no longer owns.
func (s *SQLiteCronStore) RecordActivationCardAttempt(ctx context.Context, jobID string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin activation card attempt for job %q: %w", jobID, err)
	}
	defer func() { _ = tx.Rollback() }()
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT attempts FROM cron_activation_cards WHERE job_id = ? AND sent_at IS NULL`, jobID).Scan(&attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read activation card for job %q: %w", jobID, err)
	}
	if attempts >= MaxActivationCardAttempts {
		return fmt.Errorf("activation card for job %q exhausted %d attempts", jobID, MaxActivationCardAttempts)
	}
	next := now.UTC().Add(activationCardBackoffBase << attempts)
	if _, err := tx.ExecContext(ctx, `UPDATE cron_activation_cards SET attempts = attempts + 1, next_attempt_at = ? WHERE job_id = ? AND sent_at IS NULL`, next, jobID); err != nil {
		return fmt.Errorf("record activation card attempt for job %q: %w", jobID, err)
	}
	return tx.Commit()
}

func insertActivationCardTx(ctx context.Context, tx *sql.Tx, job CronJob) error {
	createdAt := job.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO cron_activation_cards (job_id, created_at, attempts) VALUES (?, ?, 0)`, job.ID, createdAt.UTC()); err != nil {
		return fmt.Errorf("insert activation card for job %q: %w", job.ID, err)
	}
	return nil
}

// UpdateJobDeliveryTarget moves a pending job's delivery destination
// (chat/thread) before its activation card is presented, so the destination
// the card shows always matches the stored target. Only unapproved jobs are
// eligible: updating an approved job would revoke its approval through the
// definition invalidation trigger, so that is rejected instead. The plain
// UPDATE keeps the definition-revision and review-revision triggers in play,
// which invalidate any digest prepared for the previous destination.
func (s *SQLiteCronStore) UpdateJobDeliveryTarget(ctx context.Context, owner, jobID string, chatID int64, threadID int) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE cron_jobs
		SET target_chat_id = ?, target_thread_id = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND owner_user_id = ?
		  AND NOT EXISTS (SELECT 1 FROM cron_job_approvals a WHERE a.job_id = cron_jobs.id)`,
		chatID, threadID, jobID, owner)
	if err != nil {
		return fmt.Errorf("update delivery target for job %q: %w", jobID, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify delivery target update for job %q: %w", jobID, err)
	}
	if updated == 0 {
		return fmt.Errorf("cron job %q is not a pending job of this owner; delivery target unchanged", jobID)
	}
	return nil
}

// activationCardQueue is the optional store capability used by the CLI
// creation path. Only SQLiteCronStore implements it; Service reaches it by
// type assertion, so a store that cannot queue cards fails loudly instead of
// silently dropping the card.
type activationCardQueue interface {
	CreateJobWithActivationCard(ctx context.Context, job CronJob) error
}
