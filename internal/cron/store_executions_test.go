package cron

import (
	"context"
	"database/sql"
	"path/filepath"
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
	for _, want := range []string{"delivery_status", "delivery_error"} {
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
}
