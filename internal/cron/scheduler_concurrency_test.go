package cron

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

type mutatingCronRuntime struct {
	store *SQLiteCronStore
}

func (r *mutatingCronRuntime) ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error) {
	current, err := r.store.GetJob(ctx, job.ID)
	if err != nil {
		return nil, err
	}
	current.Prompt = "changed while running"
	current.Active = false
	if err := r.store.UpdateJob(ctx, *current); err != nil {
		return nil, err
	}
	return &ExecutionResult{Output: "ok"}, nil
}

func TestSchedulerDoesNotOverwriteChangesMadeDuringRun(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	due := now.Add(-time.Minute)
	job := CronJob{ID: "concurrent-job", OwnerUserID: "123", ScheduleType: "cron",
		CronExpr: "0 9 * * *", Prompt: "original", Active: true, NextRunAt: &due}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewScheduler(store, &mutatingCronRuntime{store: store}, staticClock{now: now}, SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored.Prompt != "changed while running" || stored.Active {
		t.Fatalf("concurrent edits were overwritten: %+v", stored)
	}
}

func TestReapprovalDuringRunStillAppliesCompletion(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	due := time.Now().UTC().Add(-time.Minute)
	job := CronJob{ID: "reapproved", OwnerUserID: "123", TargetChatID: 123,
		ScheduleType: "once", RunAt: &due, NextRunAt: &due, Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	definition, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("a", 64)
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, definition, policy); err != nil {
		t.Fatal(err)
	}
	// The owner approves the unchanged job again while the first run is in
	// flight; this bumps the review revision but not the definition revision.
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, definition, policy); err != nil {
		t.Fatal(err)
	}

	job.LastStatus = "success"
	job.Active = false
	job.NextRunAt = nil
	if err := store.WithTx(ctx, func(tx *sql.Tx) error {
		return store.UpdateJobTx(ctx, tx, job)
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.Active || stored.LastStatus != "success" {
		t.Fatalf("re-approval made completion stale and would re-dispatch: %+v", stored)
	}
}

func TestDefinitionEditDuringRunSkipsCompletion(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	due := time.Now().UTC().Add(-time.Minute)
	job := CronJob{ID: "edited", OwnerUserID: "123", TargetChatID: 123,
		ScheduleType: "once", RunAt: &due, NextRunAt: &due, Prompt: "original", Active: true, LastStatus: "idle"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	current, err := store.GetJob(ctx, job.ID)
	if err != nil || current == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	current.Prompt = "edited while running"
	if err := store.UpdateJob(ctx, *current); err != nil {
		t.Fatal(err)
	}

	job.LastStatus = "success"
	job.Active = false
	job.NextRunAt = nil
	if err := store.WithTx(ctx, func(tx *sql.Tx) error {
		return store.UpdateJobTx(ctx, tx, job)
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.Prompt != "edited while running" || !stored.Active || stored.LastStatus != "idle" {
		t.Fatalf("stale completion overwrote or reported the edited job: %+v", stored)
	}
}
