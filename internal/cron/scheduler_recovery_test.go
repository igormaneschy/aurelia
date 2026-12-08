package cron

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type observingRuntime struct {
	store      *fakeCronStore
	sawRunning bool
}

func (r *observingRuntime) ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error) {
	for _, exec := range r.store.executions {
		if exec.JobID == job.ID && exec.Status == ExecutionStatusRunning {
			r.sawRunning = true
		}
	}
	return &ExecutionResult{Output: "ok"}, nil
}

func TestSchedulerRecordsRunningBeforeExecute(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	job := CronJob{ID: "job-running-first", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "run", Active: true, LastStatus: "idle"}
	store := &fakeCronStore{dueJobs: []CronJob{job}}
	runtime := &observingRuntime{store: store}
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	if _, err := scheduler.RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if !runtime.sawRunning {
		t.Fatal("runtime did not observe a running execution before dispatch")
	}
	if len(store.executions) != 1 {
		t.Fatalf("expected one execution row, got %+v", store.executions)
	}
	if store.executions[0].Status != ExecutionStatusSuccess {
		t.Fatalf("execution status = %q, want success", store.executions[0].Status)
	}
}

func TestSchedulerStartPersistenceFailure(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	writeErr := errors.New("start write failed")
	job := CronJob{ID: "job-start-fail", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "run", Active: true, LastStatus: "idle"}
	store := &fakeCronStore{dueJobs: []CronJob{job}, recordExecErr: writeErr}
	runtime := &fakeCronRuntime{results: map[string]string{job.ID: "done"}}
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err == nil {
		t.Fatal("RunDueJobs() error = nil, want start persistence error")
	}
	if !strings.Contains(err.Error(), job.ID) || !strings.Contains(err.Error(), writeErr.Error()) {
		t.Fatalf("RunDueJobs() error = %v, want job id and start error", err)
	}
	if processed != 0 {
		t.Fatalf("processed = %d, want 0", processed)
	}
	if len(runtime.seen) != 0 {
		t.Fatalf("runtime executed jobs = %#v, want none", runtime.seen)
	}
	if len(store.executions) != 0 {
		t.Fatalf("executions = %#v, want none", store.executions)
	}
}

func TestSchedulerRemovesProvisionalRowOnApprovalRequired(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	job := CronJob{ID: "job-approval-revoked", ScheduleType: "once", Prompt: "run", Active: true, LastStatus: "idle"}
	store := &fakeCronStore{dueJobs: []CronJob{job}}
	runtime := &fakeCronRuntime{errors: map[string]error{job.ID: ErrApprovalRequired}}
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	if _, err := scheduler.RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if len(runtime.seen) != 1 {
		t.Fatalf("runtime executed jobs = %#v, want one attempt", runtime.seen)
	}
	if len(store.executions) != 0 {
		t.Fatalf("provisional executions = %#v, want none", store.executions)
	}
}
