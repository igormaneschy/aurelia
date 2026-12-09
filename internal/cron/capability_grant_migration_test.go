package cron

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapabilityGrantMigrationInvalidatesExistingApprovalsOnce(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	store, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, nil)
	jobID, err := svc.CreateJob(ctx, CronJob{
		OwnerUserID: "1", TargetChatID: 42, ScheduleType: "cron",
		CronExpr: "0 9 * * *", Prompt: "report",
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get job: %v", err)
	}
	definitionHash, err := approvalFingerprint(*job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, jobID, job.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	job, err = store.GetJob(ctx, jobID)
	if err != nil || !job.ApprovalRecorded {
		t.Fatalf("approval not recorded: %v %+v", err, job)
	}

	// Simulate a database created before the capability grant migration.
	if _, err := store.db.Exec("DELETE FROM cron_schema_migrations WHERE version = 1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	job, err = store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get reopened job: %v", err)
	}
	if job.ApprovalRecorded {
		t.Fatal("pre-migration approval survived the capability grant migration")
	}

	// A fresh approval must survive later opens because the marker is present.
	definitionHash, err = approvalFingerprint(*job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, jobID, job.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	job, err = store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get reopened job: %v", err)
	}
	if !job.ApprovalRecorded {
		t.Fatal("fresh approval was deleted by a repeated migration")
	}
}
