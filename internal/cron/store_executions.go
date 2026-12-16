package cron

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// RecordExecutionTx inserts a cron execution record within an existing transaction.
func (s *SQLiteCronStore) RecordExecutionTx(ctx context.Context, tx *sql.Tx, exec CronExecution) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cron_executions (id, job_id, started_at, finished_at, status, output_summary, error_message, delivery_status, delivery_error, session_id, cost_usd, metrics_version, turns, input_tokens, output_tokens)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, exec.ID, exec.JobID, exec.StartedAt, exec.FinishedAt, exec.Status, exec.OutputSummary, exec.ErrorMessage, exec.DeliveryStatus, exec.DeliveryError, exec.SessionID, exec.CostUSD, exec.MetricsVersion, exec.Turns, exec.InputTokens, exec.OutputTokens)
	if err != nil {
		return fmt.Errorf("insert cron execution: %w", err)
	}
	return nil
}

func (s *SQLiteCronStore) RecordExecution(ctx context.Context, exec CronExecution) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cron_executions (id, job_id, started_at, finished_at, status, output_summary, error_message, delivery_status, delivery_error, session_id, cost_usd, metrics_version, turns, input_tokens, output_tokens)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, exec.ID, exec.JobID, exec.StartedAt, exec.FinishedAt, exec.Status, exec.OutputSummary, exec.ErrorMessage, exec.DeliveryStatus, exec.DeliveryError, exec.SessionID, exec.CostUSD, exec.MetricsVersion, exec.Turns, exec.InputTokens, exec.OutputTokens)
	if err != nil {
		return fmt.Errorf("insert cron execution: %w", err)
	}
	return nil
}

// UpdateExecutionTx updates an execution row created before dispatch.
func (s *SQLiteCronStore) UpdateExecutionTx(ctx context.Context, tx *sql.Tx, exec CronExecution) error {
	result, err := tx.ExecContext(ctx, `
		UPDATE cron_executions
		SET finished_at = ?, status = ?, output_summary = ?, error_message = ?,
		    delivery_status = ?, delivery_error = ?, session_id = ?, cost_usd = ?,
		    metrics_version = ?, turns = ?, input_tokens = ?, output_tokens = ?
		WHERE id = ? AND job_id = ?
	`, exec.FinishedAt, exec.Status, exec.OutputSummary, exec.ErrorMessage, exec.DeliveryStatus, exec.DeliveryError, exec.SessionID, exec.CostUSD, exec.MetricsVersion, exec.Turns, exec.InputTokens, exec.OutputTokens, exec.ID, exec.JobID)
	if err != nil {
		return fmt.Errorf("update cron execution: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify cron execution update: %w", err)
	}
	if updated == 0 {
		return fmt.Errorf("cron execution %s not found", exec.ID)
	}
	return nil
}

// DeleteExecution removes a provisional execution row.
func (s *SQLiteCronStore) DeleteExecution(ctx context.Context, executionID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM cron_executions WHERE id = ?`, executionID); err != nil {
		return fmt.Errorf("delete cron execution: %w", err)
	}
	return nil
}

// ReconcileStaleExecutions marks runs from a previous process as interrupted.
// Once jobs are deactivated so they do not run again; recurring jobs keep their
// next schedule.
func (s *SQLiteCronStore) ReconcileStaleExecutions(ctx context.Context, now time.Time) (int, error) {
	type staleExecution struct {
		id    string
		jobID string
	}

	reconciled := 0
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, job_id FROM cron_executions WHERE status = ?`, ExecutionStatusRunning)
		if err != nil {
			return fmt.Errorf("list running cron executions: %w", err)
		}
		var stale []staleExecution
		for rows.Next() {
			var row staleExecution
			if err := rows.Scan(&row.id, &row.jobID); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan running cron execution: %w", err)
			}
			stale = append(stale, row)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("running cron execution rows: %w", err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("close running cron execution rows: %w", err)
		}

		const interruptedMessage = "daemon restarted before the run completed"
		for _, row := range stale {
			result, err := tx.ExecContext(ctx, `
				UPDATE cron_executions
				SET status = ?, finished_at = ?, error_message = ?
				WHERE id = ? AND status = ?
			`, ExecutionStatusInterrupted, now.UTC(), interruptedMessage, row.id, ExecutionStatusRunning)
			if err != nil {
				return fmt.Errorf("mark cron execution %s interrupted: %w", row.id, err)
			}
			updated, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("verify cron execution %s reconciliation: %w", row.id, err)
			}
			if updated == 0 {
				continue
			}

			if _, err := tx.ExecContext(ctx, `
				UPDATE cron_jobs
				SET active = 0, next_run_at = NULL, last_run_at = ?,
				    last_status = ?, last_error = ?, updated_at = CURRENT_TIMESTAMP
				WHERE id = ? AND LOWER(schedule_type) = 'once'
			`, now.UTC(), ExecutionStatusInterrupted, interruptedMessage, row.jobID); err != nil {
				return fmt.Errorf("reconcile once cron job %s: %w", row.jobID, err)
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE cron_jobs
				SET last_run_at = ?, last_status = ?, last_error = ?, updated_at = CURRENT_TIMESTAMP
				WHERE id = ? AND LOWER(schedule_type) <> 'once'
			`, now.UTC(), ExecutionStatusInterrupted, interruptedMessage, row.jobID); err != nil {
				return fmt.Errorf("reconcile recurring cron job %s: %w", row.jobID, err)
			}
			reconciled++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return reconciled, nil
}

func (s *SQLiteCronStore) ListExecutionsByJob(ctx context.Context, jobID string) ([]CronExecution, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, job_id, started_at, finished_at, status, output_summary, error_message,
		       COALESCE(delivery_status, ''), COALESCE(delivery_error, ''),
		       COALESCE(session_id, ''), COALESCE(cost_usd, 0),
		       COALESCE(metrics_version, 0), COALESCE(turns, 0),
		       COALESCE(input_tokens, 0), COALESCE(output_tokens, 0)
		FROM cron_executions
		WHERE job_id = ?
		ORDER BY started_at ASC, id ASC
	`, jobID)
	if err != nil {
		return nil, fmt.Errorf("list cron executions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var executions []CronExecution
	for rows.Next() {
		var exec CronExecution
		var finishedAt sql.NullTime
		if err := rows.Scan(&exec.ID, &exec.JobID, &exec.StartedAt, &finishedAt, &exec.Status, &exec.OutputSummary, &exec.ErrorMessage, &exec.DeliveryStatus, &exec.DeliveryError, &exec.SessionID, &exec.CostUSD, &exec.MetricsVersion, &exec.Turns, &exec.InputTokens, &exec.OutputTokens); err != nil {
			return nil, fmt.Errorf("scan cron execution row: %w", err)
		}
		if finishedAt.Valid {
			ts := finishedAt.Time
			exec.FinishedAt = &ts
		}
		executions = append(executions, exec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cron execution rows: %w", err)
	}
	return executions, nil
}
