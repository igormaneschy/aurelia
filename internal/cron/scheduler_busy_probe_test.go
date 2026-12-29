package cron

import (
	"context"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// A due once job whose liveness ping meets a busy probe slot must run to
// completion. The holder's first ping is never answered and ends at its own
// two-second deadline, which frees the slot for the scheduler's liveness ping.
// The assertions check the outcome: the bridge received the query (it reports
// done:<id>), the execution succeeded, and the completed once job is inactive
// with its next run cleared.
func TestSchedulerRunsDueJobWhenProbeSlotIsBusy(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	b := bridge.New("../bridge/testdata", "probe_hold.cjs")
	t.Cleanup(b.Stop)
	store := newTestCronStore(t)
	runtime := NewBridgeCronRuntime(b, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "")
	runtime.SetApprovalStore(store)
	now := time.Now().UTC()
	job := createCronJobForCancellation(t, ctx, store, runtime, now.Add(-time.Minute))
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	holdCtx, releaseHold := context.WithTimeout(ctx, 2*time.Second)
	defer releaseHold()
	if _, err := b.Execute(holdCtx, bridge.Request{Command: "ping"}); err != nil {
		t.Fatalf("hold the probe slot: %v", err)
	}

	finished := make(chan error, 1)
	go func() {
		_, err := scheduler.RunDueJobs(ctx)
		finished <- err
	}()
	waitForCronBridgeState(t, ctx, b, "done:")
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("RunDueJobs() = %v, want nil", err)
		}
	case <-ctx.Done():
		t.Fatal("scheduler did not finish the job")
	}

	executions, err := store.ListExecutionsByJob(ctx, job.ID)
	if err != nil || len(executions) != 1 {
		t.Fatalf("ListExecutionsByJob(%s) = %+v, %v; want one execution", job.ID, executions, err)
	}
	if exec := executions[0]; exec.Status != ExecutionStatusSuccess {
		t.Fatalf("execution status = %q (error %q), want %q", exec.Status, exec.ErrorMessage, ExecutionStatusSuccess)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetJob(%s) = %+v, %v", job.ID, stored, err)
	}
	if stored.LastStatus != ExecutionStatusSuccess {
		t.Fatalf("last_status = %q, want %q", stored.LastStatus, ExecutionStatusSuccess)
	}
	if stored.Active || stored.NextRunAt != nil {
		t.Fatalf("completed once job: active=%v next_run_at=%v, want inactive with next run cleared", stored.Active, stored.NextRunAt)
	}
}
