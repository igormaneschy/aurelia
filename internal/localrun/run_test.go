package localrun

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRequestCancelBeforeSetCancel(t *testing.T) {
	run := newRun("", 1, 0, 0, "", 0, time.Now)
	var calls atomic.Int32
	run.requestCancel()

	run.setCancel(func() { calls.Add(1) })
	if got := calls.Load(); got != 1 {
		t.Fatalf("cancel calls after setCancel = %d, want 1", got)
	}
}

func TestRequestCancelAfterSetCancel(t *testing.T) {
	run := newRun("", 1, 0, 0, "", 0, time.Now)
	var calls atomic.Int32
	run.setCancel(func() { calls.Add(1) })

	run.requestCancel()
	if got := calls.Load(); got != 1 {
		t.Fatalf("cancel calls = %d, want 1", got)
	}
}

func TestRequestCancelTerminalIsNoOp(t *testing.T) {
	run := newRun("", 1, 0, 0, "", 0, time.Now)
	var calls atomic.Int32
	run.setCancel(func() { calls.Add(1) })
	run.finish(StateCompleted, "", time.Now())

	run.requestCancel()
	if got := calls.Load(); got != 0 {
		t.Fatalf("cancel calls on terminal run = %d, want 0", got)
	}
	if got := run.State(); got != StateCompleted {
		t.Fatalf("state after cancel on terminal run = %q, want completed", got)
	}
}

func TestRequestCancelConcurrentWithSetCancel(t *testing.T) {
	const iterations = 200
	for i := 0; i < iterations; i++ {
		run := newRun("", int64(i), 0, 0, "", 0, time.Now)
		var calls atomic.Int32
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			run.setCancel(func() { calls.Add(1) })
		}()
		go func() {
			defer wg.Done()
			<-start
			run.requestCancel()
		}()
		close(start)
		wg.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("iteration %d: cancel calls = %d, want 1", i, got)
		}
	}
}
