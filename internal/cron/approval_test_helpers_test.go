package cron

import (
	"context"
	"time"
)

// saveApproval supplies the current review revision for isolated store tests.
// It approves as of the zero instant, which every real one-shot run time is
// after, so existing fixtures keep their approval semantics; run-time expiry
// is tested against saveApprovalAtRevision directly with a controlled clock.
func (s *SQLiteCronStore) saveApproval(ctx context.Context, jobID, owner, definitionHash, policyHash string) error {
	revision, err := s.reviewRevision(ctx, jobID, owner)
	if err != nil {
		return err
	}
	return s.saveApprovalAtRevision(ctx, jobID, owner, definitionHash, policyHash, revision, time.Time{})
}
