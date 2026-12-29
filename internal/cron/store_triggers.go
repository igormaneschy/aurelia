package cron

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	invalidatesTrigger   = "cron_job_definition_invalidates_approval"
	revisionTrigger      = "cron_job_definition_revision_on_change"
	reviewVersionTrigger = "cron_review_version_on_change"
)

// definitionTrigger is one trigger the store owns. Its create statement is the exact text earlier
// binaries used, so an older binary still finds the same trigger.
type definitionTrigger struct {
	name   string
	create string
}

// reviewVersionTrigger bumps a job's review revision on a definition change; it is the same
// statement initializeReviewVersions used to create on every open.
// invalidatesTrigger deletes a job's approval when its definition changes. revisionTrigger bumps
// definition_revision, which isolates "the definition changed" from approval bookkeeping: approving the
// same definition again must not make an in-flight completion look stale and cause a duplicate dispatch.
var definitionTriggers = []definitionTrigger{
	{name: invalidatesTrigger, create: `CREATE TRIGGER cron_job_definition_invalidates_approval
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
			INSERT INTO cron_approval_notices (job_id, created_at)
				SELECT NEW.id, CURRENT_TIMESTAMP WHERE EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = NEW.id)
				ON CONFLICT(job_id) DO UPDATE SET created_at = excluded.created_at, sent_at = NULL, attempts = 0, next_attempt_at = NULL
				WHERE cron_approval_notices.sent_at IS NOT NULL;
			DELETE FROM cron_job_approvals WHERE job_id = NEW.id;
		END`},
	{name: revisionTrigger, create: `CREATE TRIGGER cron_job_definition_revision_on_change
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
		END`},
	{name: reviewVersionTrigger, create: `CREATE TRIGGER cron_review_version_on_change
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
	END`},
}

// ensureDefinitionTriggers creates or replaces the definition triggers in one transaction.
// BEGIN IMMEDIATE takes the write lock before any read, so the busy timeout covers the wait for
// the lock and a deferred transaction cannot fail with SQLITE_BUSY when it upgrades. Another
// process sees either the old trigger or the new one, never neither, and two opens cannot
// interleave their DROP and CREATE. A stored body that already matches is left alone, so an
// unchanged database is not rewritten on every open.
func (s *SQLiteCronStore) ensureDefinitionTriggers() (err error) {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open cron trigger migration connection: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin cron trigger migration: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if _, rollbackErr := conn.ExecContext(ctx, "ROLLBACK"); rollbackErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback cron trigger migration: %w", rollbackErr))
		}
	}()
	for _, trigger := range definitionTriggers {
		if err := replaceTriggerIfStale(ctx, conn, trigger); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit cron trigger migration: %w", err)
	}
	committed = true
	return nil
}

// replaceTriggerIfStale recreates a trigger only when its stored body differs from the expected one.
func replaceTriggerIfStale(ctx context.Context, conn *sql.Conn, trigger definitionTrigger) error {
	var stored string
	err := conn.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = ?", trigger.name).Scan(&stored)
	switch {
	case err == nil && sameSQL(stored, trigger.create):
		return nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("read cron trigger %s: %w", trigger.name, err)
	}
	if _, err := conn.ExecContext(ctx, "DROP TRIGGER IF EXISTS "+trigger.name); err != nil {
		return fmt.Errorf("drop cron trigger %s: %w", trigger.name, err)
	}
	if _, err := conn.ExecContext(ctx, trigger.create); err != nil {
		return fmt.Errorf("create cron trigger %s: %w", trigger.name, err)
	}
	return nil
}

// sameSQL compares two statements ignoring differences in whitespace.
func sameSQL(a, b string) bool {
	return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
}
