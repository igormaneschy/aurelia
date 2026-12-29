package cron

import (
	"context"
	"fmt"
	"time"
)

// cron_approval_notices holds one row per outstanding approval invalidation. Only the statements
// here and in the approval paths write it, so a notice never touches approvals or revisions.

// insertApprovalNoticeSQL queues a notice; an existing row is the same outstanding invalidation.
const insertApprovalNoticeSQL = `INSERT INTO cron_approval_notices (job_id, created_at)
	VALUES (?, CURRENT_TIMESTAMP) ON CONFLICT(job_id) DO NOTHING`

// ListDueApprovalNotices returns unsent notices whose job is active and due now, and whose backoff
// has elapsed. The filter matches the scheduler's due query, so inactive jobs cannot crowd out others.
func (s *SQLiteCronStore) ListDueApprovalNotices(ctx context.Context, now time.Time, limit int) ([]ApprovalNoticeDue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.job_id, n.attempts FROM cron_approval_notices n
		JOIN cron_jobs j ON j.id = n.job_id
		WHERE n.sent_at IS NULL AND (n.next_attempt_at IS NULL OR n.next_attempt_at <= ?)
		AND j.active = 1 AND j.next_run_at IS NOT NULL AND j.next_run_at <= ?
		ORDER BY n.created_at, n.job_id LIMIT ?`, now.UTC(), now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list due approval notices: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var due []ApprovalNoticeDue
	for rows.Next() {
		var d ApprovalNoticeDue
		if err := rows.Scan(&d.JobID, &d.Attempts); err != nil {
			return nil, fmt.Errorf("scan approval notice: %w", err)
		}
		due = append(due, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read approval notices: %w", err)
	}
	return due, nil
}

// MarkApprovalNoticeSent records a delivered notice so it is never sent again.
func (s *SQLiteCronStore) MarkApprovalNoticeSent(ctx context.Context, jobID string, sentAt time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE cron_approval_notices SET sent_at = ? WHERE job_id = ?`, sentAt.UTC(), jobID); err != nil {
		return fmt.Errorf("mark approval notice sent for job %q: %w", jobID, err)
	}
	return nil
}

// RecordApprovalNoticeAttempt stores a failed attempt and when the next one may run.
func (s *SQLiteCronStore) RecordApprovalNoticeAttempt(ctx context.Context, jobID string, attempts int, nextAt time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE cron_approval_notices SET attempts = ?, next_attempt_at = ? WHERE job_id = ?`, attempts, nextAt.UTC(), jobID); err != nil {
		return fmt.Errorf("record approval notice attempt for job %q: %w", jobID, err)
	}
	return nil
}
