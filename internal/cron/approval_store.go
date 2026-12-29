package cron

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrOneShotRunAtReached marks an approval rejected inside the approval
// transaction because a one-shot job's run time is not after the approval
// instant. Distinguishable so review surfaces can explain that an overdue
// job can no longer be approved.
var ErrOneShotRunAtReached = errors.New("cron one-shot run time already reached")

// saveApprovalAtRevision persists a reviewed definition. Its caller must
// authenticate the human and independently compute the effective policy hash
// and supply now — the approval instant from the caller's clock, because the
// store has none. For every approval path, including private review, a
// one-shot job whose run time is not after now is rejected.
func (s *SQLiteCronStore) saveApprovalAtRevision(ctx context.Context, jobID, owner, definitionHash, policyHash string, revision int64, now time.Time) error {
	if owner == "" || !validApprovalHash(definitionHash) || !validApprovalHash(policyHash) {
		return fmt.Errorf("invalid approval for job %q: owner and two SHA-256 hashes required", jobID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin approval for job %q: %w", jobID, err)
	}
	defer func() { _ = tx.Rollback() }()
	job, err := approvalJob(ctx, tx, jobID, owner)
	if err != nil {
		return err
	}
	// An expired one-shot is never approved: the check runs inside the
	// transaction so a race with dispatch cannot slip an approval through.
	if oneShotRunAtReached(*job, now) {
		return fmt.Errorf("reject approval for job %q: %w", jobID, ErrOneShotRunAtReached)
	}
	current, err := approvalFingerprint(*job)
	if err != nil {
		return err
	}
	if current != definitionHash {
		return fmt.Errorf("approval for job %q is stale", jobID)
	}
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM cron_job_review_versions WHERE job_id = ?`, jobID).Scan(&currentRevision); err != nil {
		return fmt.Errorf("read review revision for job %q: %w", jobID, err)
	}
	if currentRevision != revision {
		return fmt.Errorf("approval review for job %q is stale", jobID)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cron_job_approvals
		(job_id, owner_user_id, definition_hash, policy_hash) VALUES (?, ?, ?, ?)
		ON CONFLICT(job_id) DO UPDATE SET owner_user_id=excluded.owner_user_id,
		definition_hash=excluded.definition_hash, policy_hash=excluded.policy_hash,
		approved_at=CURRENT_TIMESTAMP`, jobID, owner, definitionHash, policyHash)
	if err != nil {
		return fmt.Errorf("store approval for job %q: %w", jobID, err)
	}
	// A saved approval answers any outstanding invalidation notice.
	if _, err := tx.ExecContext(ctx, `DELETE FROM cron_approval_notices WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("clear approval notice for job %q: %w", jobID, err)
	}
	// Approving retires the activation card: it is no longer pending.
	if _, err := tx.ExecContext(ctx, `DELETE FROM cron_activation_cards WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("retire activation card for job %q: %w", jobID, err)
	}
	return tx.Commit()
}

// oneShotRunAtReached reports whether a one-shot job's run time is not after
// the approval instant. The store has no clock: ApprovalReviews supplies the
// injected clock's now.
func oneShotRunAtReached(job CronJob, now time.Time) bool {
	return job.ScheduleType == "once" && job.RunAt != nil && !job.RunAt.After(now)
}

func approvalJob(ctx context.Context, tx *sql.Tx, jobID, owner string) (*CronJob, error) {
	row := tx.QueryRowContext(ctx, `SELECT id, owner_user_id, target_chat_id, target_thread_id,
		cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		definition_revision,
		COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs WHERE id = ? AND owner_user_id = ?`, jobID, owner)
	job, err := scanCronJob(row)
	if err != nil {
		return nil, fmt.Errorf("approval job %q unavailable: %w", jobID, err)
	}
	return job, nil
}

func (s *SQLiteCronStore) matchesApproval(ctx context.Context, job CronJob, policyHash string) (bool, error) {
	if job.OwnerUserID == "" || !validApprovalHash(policyHash) {
		return false, nil
	}
	definitionHash, err := approvalFingerprint(job)
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, fmt.Errorf("begin approval check for job %q: %w", job.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	current, err := approvalJob(ctx, tx, job.ID, job.OwnerUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	currentHash, err := approvalFingerprint(*current)
	if err != nil || !current.Active || current.reviewRevision != job.reviewRevision || currentHash != definitionHash {
		return false, err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cron_job_approvals
		WHERE job_id = ? AND owner_user_id = ? AND definition_hash = ? AND policy_hash = ?`,
		job.ID, job.OwnerUserID, definitionHash, policyHash).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("read approval for job %q: %w", job.ID, err)
	}
	return count == 1, nil
}

// discardMismatchedApproval prevents an outdated grant from occupying the due
// queue. A concurrently approved matching policy is never deleted.
func (s *SQLiteCronStore) discardMismatchedApproval(ctx context.Context, job CronJob, policyHash string) error {
	definitionHash, err := approvalFingerprint(job)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin discard for job %q: %w", job.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The delete matches only the current definition with another policy, so it never removes a
	// concurrently saved approval for the current policy; no revision guard is needed.
	result, err := tx.ExecContext(ctx, `DELETE FROM cron_job_approvals
		WHERE job_id = ? AND owner_user_id = ? AND definition_hash = ? AND policy_hash <> ?`,
		job.ID, job.OwnerUserID, definitionHash, policyHash)
	if err != nil {
		return fmt.Errorf("discard outdated approval for job %q: %w", job.ID, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify discard for job %q: %w", job.ID, err)
	}
	if n > 0 {
		if _, err := tx.ExecContext(ctx, insertApprovalNoticeSQL, job.ID); err != nil {
			return fmt.Errorf("queue approval notice for job %q: %w", job.ID, err)
		}
	}
	return tx.Commit()
}

func (s *SQLiteCronStore) revokeApproval(ctx context.Context, jobID, owner string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM cron_job_approvals WHERE job_id = ? AND owner_user_id = ?`, jobID, owner)
	if err != nil {
		return fmt.Errorf("revoke approval for job %q: %w", jobID, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify approval revocation for job %q: %w", jobID, err)
	}
	if count == 0 {
		return errors.New("approval not found")
	}
	return nil
}

func (s *SQLiteCronStore) reviewRevision(ctx context.Context, jobID, owner string) (int64, error) {
	var revision int64
	err := s.db.QueryRowContext(ctx, `SELECT v.revision FROM cron_job_review_versions v
		JOIN cron_jobs j ON j.id = v.job_id WHERE j.id = ? AND j.owner_user_id = ?`, jobID, owner).Scan(&revision)
	if err != nil {
		return 0, fmt.Errorf("read review revision for job %q: %w", jobID, err)
	}
	return revision, nil
}

func validApprovalHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
