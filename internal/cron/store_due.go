package cron

import (
	"context"
	"fmt"
	"time"
)

// ListDueJobs returns up to limit due approved jobs from the head of the queue.
func (s *SQLiteCronStore) ListDueJobs(ctx context.Context, now time.Time, limit int) ([]CronJob, error) {
	return s.listDuePage(ctx, now, nil, limit)
}

// ListDueJobsAfter returns up to limit due approved jobs strictly after the
// cursor in (next_run_at, id) order. A nil cursor starts at the head.
func (s *SQLiteCronStore) ListDueJobsAfter(ctx context.Context, now time.Time, after *dueCursor, limit int) ([]CronJob, error) {
	return s.listDuePage(ctx, now, after, limit)
}

func (s *SQLiteCronStore) listDuePage(ctx context.Context, now time.Time, after *dueCursor, limit int) ([]CronJob, error) {
	if limit <= 0 {
		limit = 20
	}
	keyset := ""
	args := []any{now.UTC()}
	if after != nil {
		keyset = " AND (next_run_at > ? OR (next_run_at = ? AND id > ?))"
		args = append(args, after.nextRunAt.UTC(), after.nextRunAt.UTC(), after.jobID)
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_user_id, target_chat_id, target_thread_id, cwd, agent_name, timezone, schedule_type, cron_expr, run_at, prompt, mcp_servers, allow_memory_admin, active,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at,
		       definition_revision,
		       COALESCE((SELECT revision FROM cron_job_review_versions WHERE job_id = cron_jobs.id), -1),
		       EXISTS (SELECT 1 FROM cron_job_approvals WHERE job_id = cron_jobs.id)
		FROM cron_jobs
		WHERE active = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?`+keyset+`
		AND EXISTS (SELECT 1 FROM cron_job_approvals a WHERE a.job_id = cron_jobs.id)
		ORDER BY next_run_at ASC, id ASC
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list due cron jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanCronJobs(rows)
}
