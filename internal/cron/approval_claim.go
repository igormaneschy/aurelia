package cron

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// claimApprovedDispatch is the dispatch linearization point. A committed claim
// is in flight; a later revocation prevents future claims, not this one.
func (s *SQLiteCronStore) claimApprovedDispatch(ctx context.Context, job CronJob, policyHash string) (bool, error) {
	if job.OwnerUserID == "" || !validApprovalHash(policyHash) {
		return false, nil
	}
	definitionHash, err := approvalFingerprint(job)
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin dispatch claim for %q: %w", job.ID, err)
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
	if err != nil || count != 1 {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cron_job_dispatch_claims (job_id, claimed_at)
		VALUES (?, CURRENT_TIMESTAMP) ON CONFLICT(job_id) DO UPDATE SET claimed_at = CURRENT_TIMESTAMP`, job.ID)
	if err != nil {
		return false, fmt.Errorf("record dispatch claim for %q: %w", job.ID, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit dispatch claim for %q: %w", job.ID, err)
	}
	return true, nil
}
