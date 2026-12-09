package cron

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

// failingExecutionStore fails to persist the execution of one job while
// delegating everything else to the embedded fake store.
type failingExecutionStore struct {
	*fakeCronStore
	failJobID string
	failErr   error
}

func (f *failingExecutionStore) UpdateExecutionTx(ctx context.Context, tx *sql.Tx, exec CronExecution) error {
	if exec.JobID == f.failJobID {
		return f.failErr
	}
	return f.fakeCronStore.UpdateExecutionTx(ctx, tx, exec)
}

func TestRunDueJobsContinuesAfterPersistenceFailure(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	persistErr := errors.New("execution write failed")
	store := &failingExecutionStore{
		fakeCronStore: &fakeCronStore{
			jobs: map[string]CronJob{},
			dueJobs: []CronJob{
				{
					ID:           "job-persist-fails",
					OwnerUserID:  "user-1",
					TargetChatID: 100,
					ScheduleType: "cron",
					CronExpr:     "*/5 * * * *",
					Prompt:       "first",
					Active:       true,
					LastStatus:   "idle",
				},
				{
					ID:           "job-after-failure",
					OwnerUserID:  "user-1",
					TargetChatID: 100,
					ScheduleType: "cron",
					CronExpr:     "*/5 * * * *",
					Prompt:       "second",
					Active:       true,
					LastStatus:   "idle",
				},
			},
		},
		failJobID: "job-persist-fails",
		failErr:   persistErr,
	}
	runtime := &fakeCronRuntime{results: map[string]string{
		"job-persist-fails": "first done",
		"job-after-failure": "second done",
	}}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute, Concurrency: 1})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err == nil {
		t.Fatal("expected aggregated persistence error, got nil")
	}
	if !strings.Contains(err.Error(), "job-persist-fails") {
		t.Fatalf("aggregated error does not name the failing job: %v", err)
	}
	if !strings.Contains(err.Error(), persistErr.Error()) {
		t.Fatalf("aggregated error does not carry the persistence error: %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1 (only the fully persisted job)", processed)
	}
	if len(runtime.seen) != 2 || runtime.seen[0] != "job-persist-fails" || runtime.seen[1] != "job-after-failure" {
		t.Fatalf("scheduler did not run both due jobs in order: %#v", runtime.seen)
	}
	if len(store.executions) != 2 {
		t.Fatalf("expected one running and one terminal execution, got %#v", store.executions)
	}
	var failingExecution, completedExecution *CronExecution
	for i := range store.executions {
		switch store.executions[i].JobID {
		case "job-persist-fails":
			failingExecution = &store.executions[i]
		case "job-after-failure":
			completedExecution = &store.executions[i]
		}
	}
	if failingExecution == nil || failingExecution.Status != ExecutionStatusRunning {
		t.Fatalf("failing job execution = %+v, want a running row", failingExecution)
	}
	if completedExecution == nil || completedExecution.Status != ExecutionStatusSuccess {
		t.Fatalf("completed job execution = %+v, want success", completedExecution)
	}
	if job := store.jobs["job-after-failure"]; job.LastStatus != "success" {
		t.Fatalf("second job LastStatus = %q, want success", job.LastStatus)
	}
}

func TestRunDueJobsRecordsExecutionFailure(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-run-fails",
			OwnerUserID:  "user-1",
			TargetChatID: 100,
			ScheduleType: "cron",
			CronExpr:     "*/5 * * * *",
			Prompt:       "fails",
			Active:       true,
			LastStatus:   "idle",
		}},
	}
	runtime := &fakeCronRuntime{errors: map[string]error{"job-run-fails": errors.New("agent failed")}}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("execution failure must not become a batch error: %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1", processed)
	}
	if len(store.executions) != 1 || store.executions[0].Status != "failed" {
		t.Fatalf("expected one failed execution, got %#v", store.executions)
	}
	if got := store.jobs["job-run-fails"].LastStatus; got != "failed" {
		t.Fatalf("job LastStatus = %q, want failed", got)
	}
}
