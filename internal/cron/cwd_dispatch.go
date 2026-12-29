package cron

import (
	"context"
	"errors"
	"fmt"
	"syscall"
)

// ErrCwdUnavailable reports an approved working directory that is unreachable
// now for a proven transient system error. The dispatch builds no request,
// keeps the grant and leaves the occurrence unconsumed for a later tick.
var ErrCwdUnavailable = errors.New("approved cwd temporarily unavailable")

// errApprovedCwdDefinitive reports an effective working directory that is
// missing or invalid. The grant is revoked so the job needs a new review.
var errApprovedCwdDefinitive = errors.New("approved cwd invalid")

// transientCwdErrno pairs a system error that shows an approved directory is
// unreachable for now (stale or hung mount, or local resource exhaustion) with
// the fixed label written to logs. Other errnos, including ENOENT, EACCES, EPERM
// and EROFS, stay definitive: they revoke the grant and need a new review.
type transientCwdErrno struct {
	errno syscall.Errno
	label string
}

var transientCwdErrnos = []transientCwdErrno{
	{syscall.EIO, "EIO"},
	{syscall.ETIMEDOUT, "ETIMEDOUT"},
	{syscall.ESTALE, "ESTALE"},
	{syscall.EHOSTDOWN, "EHOSTDOWN"},
	{syscall.ENOTCONN, "ENOTCONN"},
	{syscall.EMFILE, "EMFILE"},
	{syscall.ENFILE, "ENFILE"},
	{syscall.EINTR, "EINTR"},
	{syscall.EAGAIN, "EAGAIN"},
	{syscall.ENOMEM, "ENOMEM"},
}

// classifyApprovedCwdError maps a failed validation of an effective cwd to a
// dispatch outcome. Only a listed errno is transient; every other error is
// definitive so the dispatch fails closed. The outcome never wraps the raw
// error, because its text carries the local path.
func classifyApprovedCwdError(err error) error {
	for _, t := range transientCwdErrnos {
		if errors.Is(err, t.errno) {
			return fmt.Errorf("%w: %s", ErrCwdUnavailable, t.label)
		}
	}
	return fmt.Errorf("%w: rejected", errApprovedCwdDefinitive)
}

// occurrenceDeferred reports whether a dispatch error leaves the occurrence
// unconsumed: nothing ran, so the scheduler retries on a later tick.
func occurrenceDeferred(err error) bool {
	return errors.Is(err, ErrApprovalRequired) || errors.Is(err, ErrCwdUnavailable)
}

// revokeApprovedCwdGrant removes the job's grant only while the review revision
// still equals the one the dispatch read. Every grant insert, update or delete
// bumps that revision, so a newer approval is never deleted by a stale dispatch.
func (s *SQLiteCronStore) revokeApprovedCwdGrant(ctx context.Context, job CronJob) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin revoke for job %q after cwd failure: %w", job.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM cron_job_approvals
		WHERE job_id = ? AND owner_user_id = ?
		AND (SELECT revision FROM cron_job_review_versions WHERE job_id = ?) = ?`,
		job.ID, job.OwnerUserID, job.ID, job.reviewRevision)
	if err != nil {
		return fmt.Errorf("revoke approval for job %q after cwd failure: %w", job.ID, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify revoke for job %q: %w", job.ID, err)
	}
	if n == 1 {
		if _, err := tx.ExecContext(ctx, insertApprovalNoticeSQL, job.ID); err != nil {
			return fmt.Errorf("queue approval notice for job %q: %w", job.ID, err)
		}
	}
	return tx.Commit()
}
