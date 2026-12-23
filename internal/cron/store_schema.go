package cron

import (
	"fmt"
	"strings"
)

func (s *SQLiteCronStore) initialize() error {
	query := `
	CREATE TABLE IF NOT EXISTS cron_jobs (
		id TEXT PRIMARY KEY,
		owner_user_id TEXT NOT NULL,
		target_chat_id INTEGER NOT NULL,
		target_thread_id INTEGER NOT NULL DEFAULT 0,
		cwd TEXT NOT NULL DEFAULT '',
		agent_name TEXT NOT NULL DEFAULT '',
		timezone TEXT DEFAULT '',
		schedule_type TEXT NOT NULL,
		cron_expr TEXT NOT NULL DEFAULT '',
		run_at DATETIME,
		prompt TEXT NOT NULL,
		mcp_servers TEXT NOT NULL DEFAULT '[]',
		allow_memory_admin INTEGER NOT NULL DEFAULT 0,
		active INTEGER NOT NULL DEFAULT 1,
		last_run_at DATETIME,
		next_run_at DATETIME,
		last_status TEXT NOT NULL DEFAULT 'idle',
		last_error TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		definition_revision INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS cron_job_approvals (
		job_id TEXT PRIMARY KEY REFERENCES cron_jobs(id) ON DELETE CASCADE,
		owner_user_id TEXT NOT NULL,
		definition_hash TEXT NOT NULL,
		policy_hash TEXT NOT NULL,
		approved_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS cron_job_review_versions (
		job_id TEXT PRIMARY KEY REFERENCES cron_jobs(id) ON DELETE CASCADE,
		revision INTEGER NOT NULL DEFAULT (abs(random()))
	);

	CREATE TABLE IF NOT EXISTS cron_job_dispatch_claims (
		job_id TEXT PRIMARY KEY REFERENCES cron_jobs(id) ON DELETE CASCADE,
		claimed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS cron_schema_migrations (
		version INTEGER PRIMARY KEY
	);

	CREATE TABLE IF NOT EXISTS cron_executions (
		id TEXT PRIMARY KEY,
		job_id TEXT NOT NULL,
		started_at DATETIME NOT NULL,
		finished_at DATETIME,
		status TEXT NOT NULL,
		output_summary TEXT NOT NULL DEFAULT '',
		error_message TEXT NOT NULL DEFAULT '',
		delivery_status TEXT NOT NULL DEFAULT '',
		delivery_error TEXT NOT NULL DEFAULT '',
		metrics_version INTEGER NOT NULL DEFAULT 0,
		turns INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0
	);
	`
	_, err := s.db.Exec(query)
	if err != nil {
		return fmt.Errorf("initialize cron schema: %w", err)
	}

	// Migration: add columns if missing (safe to re-run).
	// On fresh installs, CREATE TABLE already includes these columns and the
	// ALTER will fail with "duplicate column" — which is caught and ignored.
	// This pattern avoids duplicating column definitions across two code paths
	// (CREATE vs ALTER) and keeps the full schema visible in the CREATE TABLE
	// while remaining compatible with existing databases.
	for _, col := range []string{
		"ALTER TABLE cron_executions ADD COLUMN delivery_status TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE cron_executions ADD COLUMN delivery_error TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE cron_executions ADD COLUMN session_id TEXT DEFAULT ''",
		"ALTER TABLE cron_executions ADD COLUMN cost_usd REAL DEFAULT 0",
		"ALTER TABLE cron_executions ADD COLUMN tokens_used INTEGER DEFAULT 0",
		"ALTER TABLE cron_executions ADD COLUMN metrics_version INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_executions ADD COLUMN turns INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_executions ADD COLUMN input_tokens INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_executions ADD COLUMN output_tokens INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_jobs ADD COLUMN target_thread_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_jobs ADD COLUMN cwd TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE cron_jobs ADD COLUMN agent_name TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE cron_jobs ADD COLUMN timezone TEXT DEFAULT ''",
		"ALTER TABLE cron_jobs ADD COLUMN definition_revision INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE cron_jobs ADD COLUMN mcp_servers TEXT NOT NULL DEFAULT '[]'",
		"ALTER TABLE cron_jobs ADD COLUMN allow_memory_admin INTEGER NOT NULL DEFAULT 0",
	} {
		_, err := s.db.Exec(col)
		if err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("migration: %w", err)
		}
	}

	_, err = s.db.Exec(`DROP TRIGGER IF EXISTS cron_job_definition_invalidates_approval;
		CREATE TRIGGER cron_job_definition_invalidates_approval
		AFTER UPDATE OF owner_user_id, target_chat_id, target_thread_id, cwd, agent_name,
			timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin ON cron_jobs
		WHEN OLD.owner_user_id IS NOT NEW.owner_user_id
			OR OLD.target_chat_id IS NOT NEW.target_chat_id
			OR OLD.target_thread_id IS NOT NEW.target_thread_id
			OR OLD.cwd IS NOT NEW.cwd OR OLD.agent_name IS NOT NEW.agent_name
			OR OLD.timezone IS NOT NEW.timezone OR OLD.schedule_type IS NOT NEW.schedule_type
			OR OLD.cron_expr IS NOT NEW.cron_expr OR OLD.run_at IS NOT NEW.run_at
			OR OLD.prompt IS NOT NEW.prompt
			OR OLD.mcp_servers IS NOT NEW.mcp_servers
			OR OLD.allow_memory_admin IS NOT NEW.allow_memory_admin
		BEGIN
			DELETE FROM cron_job_approvals WHERE job_id = NEW.id;
		END`)
	if err != nil {
		return fmt.Errorf("create cron approval invalidation trigger: %w", err)
	}

	// definition_revision isolates "the job definition changed" from approval
	// bookkeeping. Approving the same definition again must not make an
	// in-flight completion look stale and cause a duplicate dispatch.
	_, err = s.db.Exec(`DROP TRIGGER IF EXISTS cron_job_definition_revision_on_change;
		CREATE TRIGGER cron_job_definition_revision_on_change
		AFTER UPDATE OF owner_user_id, target_chat_id, target_thread_id, cwd, agent_name,
			timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin ON cron_jobs
		WHEN OLD.owner_user_id IS NOT NEW.owner_user_id
			OR OLD.target_chat_id IS NOT NEW.target_chat_id
			OR OLD.target_thread_id IS NOT NEW.target_thread_id
			OR OLD.cwd IS NOT NEW.cwd OR OLD.agent_name IS NOT NEW.agent_name
			OR OLD.timezone IS NOT NEW.timezone OR OLD.schedule_type IS NOT NEW.schedule_type
			OR OLD.cron_expr IS NOT NEW.cron_expr OR OLD.run_at IS NOT NEW.run_at
			OR OLD.prompt IS NOT NEW.prompt
			OR OLD.mcp_servers IS NOT NEW.mcp_servers
			OR OLD.allow_memory_admin IS NOT NEW.allow_memory_admin
		BEGIN
			UPDATE cron_jobs SET definition_revision = definition_revision + 1 WHERE id = NEW.id;
		END`)
	if err != nil {
		return fmt.Errorf("create cron definition revision trigger: %w", err)
	}

	if err := s.initializeReviewVersions(); err != nil {
		return err
	}

	if err := s.applyCapabilityGrantMigration(); err != nil {
		return err
	}

	if err := s.applyActivationCardMigration(); err != nil {
		return err
	}

	// Index for ListDueJobs query
	_, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_cron_jobs_due ON cron_jobs(active, next_run_at)`)
	if err != nil {
		return fmt.Errorf("create due jobs index: %w", err)
	}

	_, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_cron_jobs_chat ON cron_jobs(target_chat_id)`)
	if err != nil {
		return fmt.Errorf("create chat jobs index: %w", err)
	}

	_, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_cron_jobs_owner ON cron_jobs(owner_user_id)`)
	if err != nil {
		return fmt.Errorf("create owner jobs index: %w", err)
	}

	// Backfill cwd from prompt text for existing jobs.
	// New jobs created via CreateJob already have cwd populated by
	// extractCwdFromPrompt at creation time, so the WHERE cwd = ''
	// filter naturally skips them — no risk of double-extraction.
	return s.backfillCronJobCwd()
}

func (s *SQLiteCronStore) backfillCronJobCwd() error {
	rows, err := s.db.Query(`SELECT id, prompt FROM cron_jobs WHERE cwd = ''`)
	if err != nil {
		return fmt.Errorf("select cron jobs for cwd backfill: %w", err)
	}
	defer func() { _ = rows.Close() }()

	updates := make(map[string]string)
	for rows.Next() {
		var id string
		var prompt string
		if err := rows.Scan(&id, &prompt); err != nil {
			return fmt.Errorf("scan cron job for cwd backfill: %w", err)
		}
		if cwd := extractCwdFromPrompt(prompt); cwd != "" {
			updates[id] = cwd
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate cron jobs for cwd backfill: %w", err)
	}

	for id, cwd := range updates {
		if _, err := s.db.Exec(`UPDATE cron_jobs SET cwd = ? WHERE id = ?`, cwd, id); err != nil {
			return fmt.Errorf("backfill cwd for cron job %q: %w", id, err)
		}
	}
	return nil
}

// applyCapabilityGrantMigration invalidates approvals recorded before cron
// gained explicit MCP and memory-admin grants. The version marker makes the
// deletion one-shot: without it, every store open would erase fresh approvals.
func (s *SQLiteCronStore) applyCapabilityGrantMigration() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin cron capability grant migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Claim the migration first so two processes opening an old database
	// cannot both act on it. The whole block is transactional: if the cleanup
	// fails, the marker is rolled back and the next open retries.
	result, err := tx.Exec(`INSERT OR IGNORE INTO cron_schema_migrations (version) VALUES (1)`)
	if err != nil {
		return fmt.Errorf("claim cron capability grant migration: %w", err)
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify cron capability grant migration: %w", err)
	}
	if claimed == 0 {
		return tx.Commit()
	}
	if _, err := tx.Exec(`DELETE FROM cron_job_approvals`); err != nil {
		return fmt.Errorf("invalidate cron approvals for capability grant: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM cron_job_dispatch_claims`); err != nil {
		return fmt.Errorf("clear cron dispatch claims for capability grant: %w", err)
	}
	return tx.Commit()
}

// applyActivationCardMigration creates the activation-card outbox. Versioned
// like the capability grant migration: existing databases get an empty table,
// so jobs that already exist never get a card, and existing approvals and
// revision triggers are untouched. Rows confer no authority; they only
// schedule presentation of the activation card.
func (s *SQLiteCronStore) applyActivationCardMigration() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin cron activation card migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Claim the migration first so two processes opening an old database
	// cannot both act on it. The whole block is transactional: if the table
	// or index fails, the marker is rolled back and the next open retries.
	result, err := tx.Exec(`INSERT OR IGNORE INTO cron_schema_migrations (version) VALUES (2)`)
	if err != nil {
		return fmt.Errorf("claim cron activation card migration: %w", err)
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify cron activation card migration: %w", err)
	}
	if claimed == 0 {
		return tx.Commit()
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS cron_activation_cards (
		job_id TEXT PRIMARY KEY REFERENCES cron_jobs(id) ON DELETE CASCADE,
		created_at DATETIME NOT NULL,
		sent_at DATETIME,
		attempts INTEGER NOT NULL DEFAULT 0,
		next_attempt_at DATETIME
	)`); err != nil {
		return fmt.Errorf("create cron activation cards table: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_cron_activation_cards_due ON cron_activation_cards(sent_at, next_attempt_at)`); err != nil {
		return fmt.Errorf("create cron activation cards index: %w", err)
	}
	return tx.Commit()
}
