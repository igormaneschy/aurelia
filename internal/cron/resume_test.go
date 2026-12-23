package cron

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestResumeJobRecalculatesNextRunForRecurringJob(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, err := NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	svc := NewService(store, nil)
	jobID, err := svc.CreateJob(ctx, CronJob{
		OwnerUserID: "1", TargetChatID: 42, ScheduleType: "cron",
		CronExpr: "0 9 * * *", Prompt: "daily report",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a paused recurring job whose next run was lost.
	if _, err := store.db.Exec(`UPDATE cron_jobs SET active = 0, next_run_at = NULL WHERE id = ?`, jobID); err != nil {
		t.Fatal(err)
	}
	if err := store.ResumeJobByOwnerAndID(ctx, "1", jobID); err != nil {
		t.Fatal(err)
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get resumed job: %v", err)
	}
	if !job.Active {
		t.Fatal("job was not resumed")
	}
	if job.NextRunAt == nil {
		t.Fatal("resumed recurring job has no next run")
	}
	if !job.NextRunAt.After(time.Now().UTC()) {
		t.Fatalf("next run %s is not in the future", job.NextRunAt)
	}
}

func TestResumeCompletedOnceJobFails(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, err := NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	past := time.Now().Add(-time.Hour).UTC()
	// The service rejects past run_at at creation; the completed one-shot
	// row this test needs is simulated via the store.
	jobID := "completed-oneshot"
	if err := store.CreateJob(ctx, CronJob{
		ID: jobID, OwnerUserID: "1", TargetChatID: 42, ScheduleType: "once",
		RunAt: &past, NextRunAt: &past, Active: true, Prompt: "one shot",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE cron_jobs SET active = 0, next_run_at = NULL WHERE id = ?`, jobID); err != nil {
		t.Fatal(err)
	}
	if err := store.ResumeJobByOwnerAndID(ctx, "1", jobID); err == nil {
		t.Fatal("completed one-shot job was resumed")
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get job: %v", err)
	}
	if job.Active {
		t.Fatal("completed one-shot job became active")
	}
}
