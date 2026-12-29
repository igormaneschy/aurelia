package cron

import "fmt"

func (s *SQLiteCronStore) initializeReviewVersions() error {
	const schema = `
	INSERT OR IGNORE INTO cron_job_review_versions (job_id) SELECT id FROM cron_jobs;
	CREATE TABLE IF NOT EXISTS cron_approval_notices (
		job_id TEXT PRIMARY KEY REFERENCES cron_jobs(id) ON DELETE CASCADE,
		created_at DATETIME NOT NULL,
		sent_at DATETIME,
		attempts INTEGER NOT NULL DEFAULT 0,
		next_attempt_at DATETIME
	);
	CREATE TRIGGER IF NOT EXISTS cron_approval_cleanup_on_job_delete AFTER DELETE ON cron_jobs
	BEGIN
		DELETE FROM cron_job_approvals WHERE job_id = OLD.id;
		DELETE FROM cron_job_dispatch_claims WHERE job_id = OLD.id;
		DELETE FROM cron_job_review_versions WHERE job_id = OLD.id;
	END;
	CREATE TRIGGER IF NOT EXISTS cron_review_version_on_insert AFTER INSERT ON cron_jobs
	BEGIN
		INSERT OR IGNORE INTO cron_job_review_versions (job_id) VALUES (NEW.id);
	END;
	CREATE TRIGGER IF NOT EXISTS cron_review_version_on_active_change AFTER UPDATE OF active ON cron_jobs
	WHEN OLD.active IS NOT NEW.active
	BEGIN
		UPDATE cron_job_review_versions SET revision = revision + 1 WHERE job_id = NEW.id;
	END;
	CREATE TRIGGER IF NOT EXISTS cron_review_version_on_approval_insert AFTER INSERT ON cron_job_approvals
	BEGIN
		UPDATE cron_job_review_versions SET revision = revision + 1 WHERE job_id = NEW.job_id;
	END;
	CREATE TRIGGER IF NOT EXISTS cron_review_version_on_approval_update AFTER UPDATE ON cron_job_approvals
	BEGIN
		UPDATE cron_job_review_versions SET revision = revision + 1 WHERE job_id = NEW.job_id;
	END;
	CREATE TRIGGER IF NOT EXISTS cron_review_version_on_approval_delete AFTER DELETE ON cron_job_approvals
	BEGIN
		UPDATE cron_job_review_versions SET revision = revision + 1 WHERE job_id = OLD.job_id;
	END;`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("initialize cron review versions: %w", err)
	}
	return nil
}
