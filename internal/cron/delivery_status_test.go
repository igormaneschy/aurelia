package cron

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestDeliveryFailureDoesNotFailExecution(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	runtime.SetDelivery(func(context.Context, CronJob, *ExecutionResult, error) error {
		return errors.New("telegram unavailable")
	})
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-delivery-fail",
			OwnerUserID:  "user-1",
			TargetChatID: 100,
			ScheduleType: "cron",
			CronExpr:     "*/5 * * * *",
			Prompt:       "report",
			Active:       true,
			LastStatus:   "idle",
		}},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1", processed)
	}
	if len(store.executions) != 1 {
		t.Fatalf("expected one execution, got %#v", store.executions)
	}
	if got := store.executions[0].Status; got != "success" {
		t.Fatalf("execution Status = %q, want success", got)
	}
	if got := store.jobs["job-delivery-fail"].LastStatus; got != "success" {
		t.Fatalf("job LastStatus = %q, want success", got)
	}
	exec := store.executions[0]
	if exec.DeliveryStatus != DeliveryStatusFailed {
		t.Fatalf("execution DeliveryStatus = %q, want %q", exec.DeliveryStatus, DeliveryStatusFailed)
	}
	if exec.DeliveryError == "" {
		t.Fatal("execution DeliveryError is empty, want the delivery failure text")
	}
}

func TestNoDeliveryTargetIsSkipped(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	deliveryCalled := false
	runtime.SetDelivery(func(context.Context, CronJob, *ExecutionResult, error) error {
		deliveryCalled = true
		return nil
	})
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-no-target",
			OwnerUserID:  "user-1",
			TargetChatID: 0,
			ScheduleType: "cron",
			CronExpr:     "*/5 * * * *",
			Prompt:       "report",
			Active:       true,
			LastStatus:   "idle",
		}},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, want 1", processed)
	}
	if deliveryCalled {
		t.Fatal("delivery func was called for a job without a target chat")
	}
	if len(store.executions) != 1 {
		t.Fatalf("expected one execution, got %#v", store.executions)
	}
	exec := store.executions[0]
	if exec.Status != "success" {
		t.Fatalf("execution Status = %q, want success", exec.Status)
	}
	if exec.DeliveryStatus != DeliveryStatusSkipped {
		t.Fatalf("execution DeliveryStatus = %q, want %q", exec.DeliveryStatus, DeliveryStatusSkipped)
	}
	if got := store.jobs["job-no-target"].LastStatus; got != "success" {
		t.Fatalf("job LastStatus = %q, want success", got)
	}
}
