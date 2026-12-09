package cron

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

// saveApprovalAtRevision persists a reviewed definition. Its caller must
// authenticate the human and independently compute the effective policy hash.
func (s *SQLiteCronStore) saveApprovalAtRevision(ctx context.Context, jobID, owner, definitionHash, policyHash string, revision int64) error {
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
	return tx.Commit()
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
	_, err = s.db.ExecContext(ctx, `DELETE FROM cron_job_approvals
		WHERE job_id = ? AND owner_user_id = ? AND definition_hash = ? AND policy_hash <> ?`,
		job.ID, job.OwnerUserID, definitionHash, policyHash)
	if err != nil {
		return fmt.Errorf("discard outdated approval for job %q: %w", job.ID, err)
	}
	return nil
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
