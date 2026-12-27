package cron

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"
)

func (s *SQLiteCronStore) CreateJob(ctx context.Context, job CronJob) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cron job insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertJobTx(ctx, tx, job); err != nil {
		return err
	}
	return tx.Commit()
}

func insertJobTx(ctx context.Context, tx *sql.Tx, job CronJob) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cron_jobs (
			id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
			last_run_at, next_run_at, last_status, last_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		job.ID,
		job.OwnerUserID,
		job.TargetChatID,
		job.TargetThreadID,
		job.Cwd,
		job.AgentName,
		job.Timezone,
		job.ScheduleType,
		job.CronExpr,
		job.RunAt,
		job.Prompt,
		encodeMCPServers(job.MCPServers),
		boolToInt(job.AllowMemoryAdmin),
		boolToInt(job.Active),
		job.LastRunAt,
		job.NextRunAt,
		job.LastStatus,
		job.LastError,
	)
	if err != nil {
		return fmt.Errorf("insert cron job: %w", err)
	}
	return nil
}

// UpdateJobTx updates a cron job within an existing transaction.
// A concurrent definition edit or pause wins over stale run completion.
// Re-approval of the same definition does not, otherwise a once job could be
// dispatched twice when its owner approves it again while the first run is
// still finishing.
func (s *SQLiteCronStore) UpdateJobTx(ctx context.Context, tx *sql.Tx, job CronJob) error {
	result, err := tx.ExecContext(ctx, `
		UPDATE cron_jobs
		SET active = ?, last_run_at = ?, next_run_at = ?, last_status = ?,
		    last_error = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND active = 1 AND definition_revision = ?
	`, boolToInt(job.Active), job.LastRunAt, job.NextRunAt, job.LastStatus,
		job.LastError, job.ID, job.definitionRevision)
	if err != nil {
		return fmt.Errorf("update cron job: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify cron job update: %w", err)
	}
	if updated == 0 {
		log.Printf("cron: job %s changed or paused during execution; completion state not applied", job.ID)
	}
	return nil
}

func (s *SQLiteCronStore) UpdateJob(ctx context.Context, job CronJob) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE cron_jobs
		SET owner_user_id = ?, target_chat_id = ?, target_thread_id = ?, cwd = ?, agent_name = ?, timezone = ?, schedule_type = ?, cron_expr = ?, run_at = ?, prompt = ?, mcp_servers = ?, allow_memory_admin = ?, active = ?,
			last_run_at = ?, next_run_at = ?, last_status = ?, last_error = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`,
		job.OwnerUserID,
		job.TargetChatID,
		job.TargetThreadID,
		job.Cwd,
		job.AgentName,
		job.Timezone,
		job.ScheduleType,
		job.CronExpr,
		job.RunAt,
		job.Prompt,
		encodeMCPServers(job.MCPServers),
		boolToInt(job.AllowMemoryAdmin),
		boolToInt(job.Active),
		job.LastRunAt,
		job.NextRunAt,
		job.LastStatus,
		job.LastError,
		job.ID,
	)
	if err != nil {
		return fmt.Errorf("update cron job: %w", err)
	}
	return nil
}

func (s *SQLiteCronStore) DeleteJob(ctx context.Context, jobID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cron job delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Retire the pending activation card explicitly; the FK cascade would
	// remove it, but the transaction keeps both deletes atomic and visible.
	if _, err := tx.ExecContext(ctx, `DELETE FROM cron_activation_cards WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("delete activation card for job %q: %w", jobID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cron_jobs WHERE id = ?`, jobID); err != nil {
		return fmt.Errorf("delete cron job: %w", err)
	}
	return tx.Commit()
}

// ResolveJobIDForOwner resolves a short (prefix) ID to the full UUID, only
// within jobs owned by ownerUserID. An empty or blank owner is rejected with an
// error, and a prefix that only matches another owner's job is reported as not
// found so ownership is not revealed.
func (s *SQLiteCronStore) ResolveJobIDForOwner(ctx context.Context, ownerUserID, prefix string) (string, error) {
	if strings.TrimSpace(ownerUserID) == "" {
		return "", fmt.Errorf("owner user id is required to resolve a cron job")
	}
	if strings.ContainsAny(prefix, "%_") {
		return "", fmt.Errorf("invalid job id prefix: %q", prefix)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM cron_jobs WHERE owner_user_id = ? AND id LIKE ?`, ownerUserID, prefix+"%")
	if err != nil {
		return "", fmt.Errorf("resolve job id: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var matches []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", fmt.Errorf("scan job id: %w", err)
		}
		matches = append(matches, id)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("resolve job id rows: %w", err)
	}

	switch len(matches) {
	case 0:
		return "", fmt.Errorf("cron job %s not found", prefix)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("ambiguous job id prefix %q matches %d jobs", prefix, len(matches))
	}
}

func (s *SQLiteCronStore) GetJob(ctx context.Context, jobID string) (*CronJob, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs WHERE id = ?
	`, jobID)
	job, err := scanCronJob(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get cron job: %w", err)
	}
	return job, nil
}

func (s *SQLiteCronStore) ListJobsByChat(ctx context.Context, chatID int64) ([]CronJob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs
		WHERE target_chat_id = ?
		ORDER BY created_at ASC, id ASC
	`, chatID)
	if err != nil {
		return nil, fmt.Errorf("list cron jobs by chat: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanCronJobs(rows)
}

// ListJobsByOwner returns all cron jobs owned by the given user.
func (s *SQLiteCronStore) ListJobsByOwner(ctx context.Context, ownerUserID string) ([]CronJob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs
		WHERE owner_user_id = ?
		ORDER BY created_at ASC, id ASC
	`, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("list cron jobs by owner: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanCronJobs(rows)
}

// GetJobByOwnerAndID gets a cron job by ID scoped to the owner.
// Returns nil, nil if not found (preserves privacy).
func (s *SQLiteCronStore) GetJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) (*CronJob, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs WHERE id = ? AND owner_user_id = ?
	`, jobID, ownerUserID)
	job, err := scanCronJob(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get cron job by owner: %w", err)
	}
	return job, nil
}

// DeleteJobByOwnerAndID deletes a cron job scoped to the owner.
func (s *SQLiteCronStore) DeleteJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	fullID, err := s.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	job, err := s.GetJobByOwnerAndID(ctx, ownerUserID, fullID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	return s.DeleteJob(ctx, fullID)
}

// PauseJobByOwnerAndID pauses a cron job scoped to the owner.
func (s *SQLiteCronStore) PauseJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	fullID, err := s.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	job, err := s.GetJobByOwnerAndID(ctx, ownerUserID, fullID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	job.Active = false
	return s.UpdateJob(ctx, *job)
}

// ResumeJobByOwnerAndID resumes a cron job scoped to the owner.
func (s *SQLiteCronStore) ResumeJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	fullID, err := s.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	job, err := s.GetJobByOwnerAndID(ctx, ownerUserID, fullID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	if job.ScheduleType == "once" && job.NextRunAt == nil {
		return fmt.Errorf("cron job %s is a completed one-shot job and cannot be resumed", job.ID)
	}
	if job.ScheduleType == "cron" && job.NextRunAt == nil {
		// A paused recurring job may have lost its next run (legacy row or a
		// scheduler deactivation). Recompute it so "retomar" actually runs.
		nextRunAt, err := computeNextRunInLocation(job.CronExpr, time.Now().UTC(), job.Timezone)
		if err != nil {
			return fmt.Errorf("resume cron job %s: %w", job.ID, err)
		}
		job.NextRunAt = &nextRunAt
	}
	job.Active = true
	return s.UpdateJob(ctx, *job)
}

func (s *SQLiteCronStore) ListDueJobs(ctx context.Context, now time.Time, limit int) ([]CronJob, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs
		WHERE active = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
		AND EXISTS (SELECT 1 FROM cron_job_approvals a WHERE a.job_id = cron_jobs.id)
		ORDER BY next_run_at ASC, id ASC
		LIMIT ?
	`, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list due cron jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanCronJobs(rows)
}
