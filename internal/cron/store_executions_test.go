package cron

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSQLiteCronStore_MigratesDeliveryColumns(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "cron.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE cron_executions (
			id TEXT PRIMARY KEY,
			job_id TEXT NOT NULL,
			started_at DATETIME NOT NULL,
			finished_at DATETIME,
			status TEXT NOT NULL,
			output_summary TEXT NOT NULL DEFAULT '',
			error_message TEXT NOT NULL DEFAULT '',
			session_id TEXT DEFAULT '',
			cost_usd REAL DEFAULT 0,
			tokens_used INTEGER DEFAULT 0
		);
	`)
	if err != nil {
		_ = db.Close()
		t.Fatalf("seed legacy cron_executions schema error = %v", err)
	}
	startedAt := time.Date(2026, 3, 12, 8, 0, 0, 0, time.UTC)
	_, err = db.Exec(`
		INSERT INTO cron_executions (id, job_id, started_at, status, output_summary)
		VALUES (?, ?, ?, ?, ?)
	`, "legacy-exec", "legacy-job", startedAt, "success", "done")
	if closeErr := db.Close(); closeErr != nil {
		t.Fatalf("db.Close() error = %v", closeErr)
	}
	if err != nil {
		t.Fatalf("seed legacy cron execution error = %v", err)
	}

	store, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteCronStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	rows, err := store.db.Query("PRAGMA table_info(cron_executions)")
	if err != nil {
		t.Fatalf("PRAGMA table_info() error = %v", err)
	}
	defer func() { _ = rows.Close() }()

	columns := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan PRAGMA table_info() row: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("PRAGMA table_info() rows: %v", err)
	}
	for _, want := range []string{"delivery_status", "delivery_error", "metrics_version", "turns", "input_tokens", "output_tokens"} {
		if !columns[want] {
			t.Errorf("cron_executions is missing column %q after migration: %v", want, columns)
		}
	}

	executions, err := store.ListExecutionsByJob(context.Background(), "legacy-job")
	if err != nil {
		t.Fatalf("ListExecutionsByJob() error = %v", err)
	}
	if len(executions) != 1 {
		t.Fatalf("expected 1 legacy execution, got %d", len(executions))
	}
	if executions[0].DeliveryStatus != "" {
		t.Errorf("legacy DeliveryStatus = %q, want empty", executions[0].DeliveryStatus)
	}
	if executions[0].DeliveryError != "" {
		t.Errorf("legacy DeliveryError = %q, want empty", executions[0].DeliveryError)
	}
	if executions[0].MetricsVersion != 0 {
		t.Errorf("legacy MetricsVersion = %d, want 0", executions[0].MetricsVersion)
	}
	if executions[0].UsageKnown() {
		t.Error("legacy execution UsageKnown() = true, want false")
	}
	if total, ok := executions[0].TotalTokens(); ok || total != 0 {
		t.Errorf("legacy TotalTokens() = (%d, %v), want (0, false)", total, ok)
	}
}

func TestRecordExecutionRoundTripsMetrics(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)
	startedAt := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(3 * time.Second)
	job := CronJob{ID: "job-metrics", OwnerUserID: "user-1", ScheduleType: "once", RunAt: &startedAt, NextRunAt: &startedAt, Prompt: "run", Active: true, LastStatus: "idle"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	exec := CronExecution{
		ID:             "exec-metrics",
		JobID:          job.ID,
		StartedAt:      startedAt,
		FinishedAt:     &finishedAt,
		Status:         ExecutionStatusSuccess,
		DeliveryStatus: DeliveryStatusSuccess,
		MetricsVersion: ExecutionMetricsVersion,
		Turns:          2,
		InputTokens:    900,
		OutputTokens:   100,
	}
	if err := store.RecordExecution(ctx, exec); err != nil {
		t.Fatalf("RecordExecution() error = %v", err)
	}

	executions, err := store.ListExecutionsByJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("ListExecutionsByJob() error = %v", err)
	}
	if len(executions) != 1 {
		t.Fatalf("expected 1 execution, got %d", len(executions))
	}
	got := executions[0]
	if got.MetricsVersion != ExecutionMetricsVersion || got.Turns != 2 || got.InputTokens != 900 || got.OutputTokens != 100 {
		t.Fatalf("metrics = %+v, want version=1 turns=2 input=900 output=100", got)
	}
	if !got.UsageKnown() {
		t.Fatal("UsageKnown() = false, want true")
	}
	if total, ok := got.TotalTokens(); !ok || total != 1000 {
		t.Fatalf("TotalTokens() = (%d, %v), want (1000, true)", total, ok)
	}
}

func TestUpdateExecutionPreservesFields(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)
	startedAt := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	job := CronJob{ID: "job-update", OwnerUserID: "user-1", ScheduleType: "once", RunAt: &startedAt, NextRunAt: &startedAt, Prompt: "run", Active: true, LastStatus: "idle"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	if err := store.RecordExecution(ctx, CronExecution{ID: "exec-1", JobID: job.ID, StartedAt: startedAt, Status: ExecutionStatusRunning}); err != nil {
		t.Fatalf("RecordExecution() error = %v", err)
	}

	finishedAt := startedAt.Add(5 * time.Second)
	updated := CronExecution{
		ID:             "exec-1",
		JobID:          job.ID,
		StartedAt:      startedAt,
		FinishedAt:     &finishedAt,
		Status:         ExecutionStatusSuccess,
		OutputSummary:  "finished",
		ErrorMessage:   "",
		DeliveryStatus: DeliveryStatusFailed,
		DeliveryError:  "telegram unavailable",
		SessionID:      "session-1",
		CostUSD:        0.42,
		MetricsVersion: ExecutionMetricsVersion,
		Turns:          2,
		InputTokens:    900,
		OutputTokens:   100,
	}
	if err := store.WithTx(ctx, func(tx *sql.Tx) error {
		return store.UpdateExecutionTx(ctx, tx, updated)
	}); err != nil {
		t.Fatalf("UpdateExecutionTx() error = %v", err)
	}

	executions, err := store.ListExecutionsByJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("ListExecutionsByJob() error = %v", err)
	}
	if len(executions) != 1 {
		t.Fatalf("expected 1 execution, got %d", len(executions))
	}
	got := executions[0]
	if got.Status != ExecutionStatusSuccess || got.OutputSummary != "finished" || got.DeliveryStatus != DeliveryStatusFailed || got.DeliveryError != "telegram unavailable" || got.SessionID != "session-1" || got.CostUSD != 0.42 || got.MetricsVersion != ExecutionMetricsVersion || got.Turns != 2 || got.InputTokens != 900 || got.OutputTokens != 100 {
		t.Fatalf("updated execution = %+v, want all terminal fields preserved", got)
	}
	if total, ok := got.TotalTokens(); !ok || total != 1000 {
		t.Fatalf("TotalTokens() = (%d, %v), want (1000, true)", total, ok)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(finishedAt) {
		t.Fatalf("FinishedAt = %v, want %v", got.FinishedAt, finishedAt)
	}
}

func TestDeleteExecutionRemovesRow(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)
	startedAt := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	job := CronJob{ID: "job-delete-exec", OwnerUserID: "user-1", ScheduleType: "once", RunAt: &startedAt, NextRunAt: &startedAt, Prompt: "run", Active: true, LastStatus: "idle"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	if err := store.RecordExecution(ctx, CronExecution{ID: "exec-delete", JobID: job.ID, StartedAt: startedAt, Status: ExecutionStatusRunning}); err != nil {
		t.Fatalf("RecordExecution() error = %v", err)
	}
	if err := store.DeleteExecution(ctx, "exec-delete"); err != nil {
		t.Fatalf("DeleteExecution() error = %v", err)
	}
	executions, err := store.ListExecutionsByJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("ListExecutionsByJob() error = %v", err)
	}
	if len(executions) != 0 {
		t.Fatalf("expected no executions after delete, got %+v", executions)
	}
}

func TestReconcileStaleExecutionsDispositions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)
	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	onceRunAt := now.Add(-time.Minute)
	recurringNextRun := now.Add(time.Hour)
	onceJob := CronJob{ID: "job-once-recover", OwnerUserID: "user-1", ScheduleType: "once", RunAt: &onceRunAt, NextRunAt: &onceRunAt, Prompt: "once", Active: true, LastStatus: "idle"}
	recurringJob := CronJob{ID: "job-recurring-recover", OwnerUserID: "user-1", ScheduleType: "cron", CronExpr: "0 * * * *", NextRunAt: &recurringNextRun, Prompt: "recurring", Active: true, LastStatus: "idle"}
	if err := store.CreateJob(ctx, onceJob); err != nil {
		t.Fatalf("CreateJob(once) error = %v", err)
	}
	if err := store.CreateJob(ctx, recurringJob); err != nil {
		t.Fatalf("CreateJob(recurring) error = %v", err)
	}
	for _, execution := range []CronExecution{
		{ID: "exec-once", JobID: onceJob.ID, StartedAt: onceRunAt, Status: ExecutionStatusRunning},
		{ID: "exec-recurring", JobID: recurringJob.ID, StartedAt: now.Add(-time.Minute), Status: ExecutionStatusRunning},
	} {
		if err := store.RecordExecution(ctx, execution); err != nil {
			t.Fatalf("RecordExecution(%s) error = %v", execution.ID, err)
		}
	}

	reconciled, err := store.ReconcileStaleExecutions(ctx, now)
	if err != nil {
		t.Fatalf("ReconcileStaleExecutions() error = %v", err)
	}
	if reconciled != 2 {
		t.Fatalf("ReconcileStaleExecutions() = %d, want 2", reconciled)
	}

	for _, id := range []string{"exec-once", "exec-recurring"} {
		executions, err := store.ListExecutionsByJob(ctx, map[string]string{"exec-once": onceJob.ID, "exec-recurring": recurringJob.ID}[id])
		if err != nil || len(executions) != 1 {
			t.Fatalf("ListExecutionsByJob(%s) = %+v, %v; want one row", id, executions, err)
		}
		if executions[0].Status != ExecutionStatusInterrupted {
			t.Fatalf("%s status = %q, want interrupted", id, executions[0].Status)
		}
		if executions[0].FinishedAt == nil || !executions[0].FinishedAt.Equal(now) {
			t.Fatalf("%s FinishedAt = %v, want %v", id, executions[0].FinishedAt, now)
		}
		if !strings.Contains(executions[0].ErrorMessage, "daemon restarted") {
			t.Fatalf("%s ErrorMessage = %q, want restart reason", id, executions[0].ErrorMessage)
		}
	}

	storedOnce, err := store.GetJob(ctx, onceJob.ID)
	if err != nil || storedOnce == nil {
		t.Fatalf("GetJob(once) = %+v, %v", storedOnce, err)
	}
	if storedOnce.Active || storedOnce.NextRunAt != nil || storedOnce.LastStatus != ExecutionStatusInterrupted {
		t.Fatalf("once job = %+v, want inactive with interrupted status", storedOnce)
	}
	storedRecurring, err := store.GetJob(ctx, recurringJob.ID)
	if err != nil || storedRecurring == nil {
		t.Fatalf("GetJob(recurring) = %+v, %v", storedRecurring, err)
	}
	if !storedRecurring.Active || storedRecurring.NextRunAt == nil || !storedRecurring.NextRunAt.Equal(recurringNextRun) || storedRecurring.LastStatus != ExecutionStatusInterrupted {
		t.Fatalf("recurring job = %+v, want active with preserved next run and interrupted status", storedRecurring)
	}
}
