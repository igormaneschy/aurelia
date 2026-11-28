package cron

import "context"

// saveApproval supplies the current review revision for isolated store tests.
func (s *SQLiteCronStore) saveApproval(ctx context.Context, jobID, owner, definitionHash, policyHash string) error {
	revision, err := s.reviewRevision(ctx, jobID, owner)
	if err != nil {
		return err
	}
	return s.saveApprovalAtRevision(ctx, jobID, owner, definitionHash, policyHash, revision)
}
