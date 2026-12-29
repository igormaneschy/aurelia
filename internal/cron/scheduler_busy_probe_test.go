package cron

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// A due once job whose liveness ping meets a busy probe slot must still run.
// The slot is held by the fake's first ping; the release is a timer event, and
// the assertions are on the outcome (the query reached the bridge, and the
// execution was not failed by the liveness check).
func TestSchedulerRunsDueJobWhenProbeSlotIsBusy(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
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
	if _, err := b.Execute(ctx, bridge.Request{Command: "ping"}); err != nil {
		t.Fatalf("hold the probe slot: %v", err)
	}
	time.AfterFunc(100*time.Millisecond, func() {
		_, _ = b.ExecuteSync(ctx, bridge.Request{Command: "get-state"})
	})

	finished := make(chan error, 1)
	go func() {
		_, err := scheduler.RunDueJobs(jobCtx)
		finished <- err
	}()
	waitForCronBridgeState(t, ctx, b, "active:")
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
		t.Fatalf("ListExecutionsByJob(%s) = %+v, %v; want one execution", job.ID, executions, err)
	}
	if exec := executions[0]; strings.Contains(exec.ErrorMessage, "liveness") {
		t.Fatalf("execution failed at the liveness check instead of running: %+v", exec)
	}
}
