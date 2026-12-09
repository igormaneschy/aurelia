package cron

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestSchedulerRecordsCanceledExecution(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	b := bridge.New("../bridge/testdata", "cancel_bridge.cjs")
	t.Cleanup(b.Stop)
	store := newTestCronStore(t)
	runtime := NewBridgeCronRuntime(b, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "", "")
	runtime.SetApprovalStore(store)
	now := time.Now().UTC()
	job := createCronJobForCancellation(t, ctx, store, runtime, now.Add(-time.Minute))
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}

	finished := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("RunDueJobs panicked: %v", r)
				close(finished)
			}
		}()
		_, err := scheduler.RunDueJobs(jobCtx)
		finished <- err
	}()
	target := waitForCronBridgeState(t, ctx, b, "active:")
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("RunDueJobs() = %v, want context.Canceled", err)
		}
	case <-ctx.Done():
		t.Fatal("scheduler did not return after cancellation")
	}

	executions, err := store.ListExecutionsByJob(ctx, job.ID)
	if err != nil || len(executions) != 1 {
		t.Fatalf("ListExecutionsByJob(%s) = %+v, %v; want one persisted execution", job.ID, executions, err)
	}
	if exec := executions[0]; exec.Status != "interrupted" || !strings.Contains(exec.ErrorMessage, context.Canceled.Error()) {
		t.Fatalf("expected interrupted execution with cancellation reason, got %+v", exec)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil || stored.LastStatus != "interrupted" {
		t.Fatalf("GetJob(%s) = %+v, %v; want last_status interrupted", job.ID, stored, err)
	}
	if canceled := waitForCronBridgeState(t, ctx, b, "canceled:"); canceled != target {
		t.Fatalf("bridge canceled %q, want %q", canceled, target)
	}
}

func createCronJobForCancellation(t *testing.T, ctx context.Context, store *SQLiteCronStore, runtime *BridgeCronRuntime, due time.Time) CronJob {
	t.Helper()
	job := CronJob{ID: "job-cancel", OwnerUserID: "123", Prompt: "hold", ScheduleType: "once", RunAt: &due, NextRunAt: &due, Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	req, err := runtime.prepareJobRequest(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	policyHash, err := approvalRequestFingerprint(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, policyHash); err != nil {
		t.Fatal(err)
	}
	return job
}

func waitForCronBridgeState(t *testing.T, ctx context.Context, b *bridge.Bridge, prefix string) string {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("bridge did not report a request with state %q: %v", prefix, ctx.Err())
		case <-ticker.C:
			ev, err := b.ExecuteSync(ctx, bridge.Request{Command: "ping"})
			if err != nil {
				if strings.Contains(err.Error(), "too many active request streams") {
					continue
				}
				t.Fatal(err)
			}
			if id, found := strings.CutPrefix(ev.Content, prefix); found && id != "" {
				return id
			}
		}
	}
}
