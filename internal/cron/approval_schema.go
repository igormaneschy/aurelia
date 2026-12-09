package cron

import "fmt"

func (s *SQLiteCronStore) initializeReviewVersions() error {
	const schema = `
	INSERT OR IGNORE INTO cron_job_review_versions (job_id) SELECT id FROM cron_jobs;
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
	DROP TRIGGER IF EXISTS cron_review_version_on_change;
	CREATE TRIGGER cron_review_version_on_change
	AFTER UPDATE OF owner_user_id, target_chat_id, target_thread_id, cwd, agent_name,
		timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin ON cron_jobs
	WHEN OLD.owner_user_id IS NOT NEW.owner_user_id OR OLD.target_chat_id IS NOT NEW.target_chat_id
		OR OLD.target_thread_id IS NOT NEW.target_thread_id OR OLD.cwd IS NOT NEW.cwd
		OR OLD.agent_name IS NOT NEW.agent_name OR OLD.timezone IS NOT NEW.timezone
		OR OLD.schedule_type IS NOT NEW.schedule_type OR OLD.cron_expr IS NOT NEW.cron_expr
		OR OLD.run_at IS NOT NEW.run_at OR OLD.prompt IS NOT NEW.prompt
		OR OLD.mcp_servers IS NOT NEW.mcp_servers OR OLD.allow_memory_admin IS NOT NEW.allow_memory_admin
	BEGIN
		UPDATE cron_job_review_versions SET revision = revision + 1 WHERE job_id = NEW.id;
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
