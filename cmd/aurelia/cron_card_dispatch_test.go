package main

import (
	"context"
	"testing"
	"time"
)

// stubCardRunner blocks until its context ends, then records the stop.
type stubCardRunner struct{ stopped chan struct{} }

func (s stubCardRunner) Run(ctx context.Context, _ time.Duration) {
	<-ctx.Done()
	close(s.stopped)
}

func TestCardRunnerStopsBeforeShutdownReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{cronCtx: ctx, cronCancel: cancel}
	runner := stubCardRunner{stopped: make(chan struct{})}
	a.launchCardRunner(runner)
	a.cronCancel()
	a.waitCronCardDispatcher()
	select {
	case <-runner.stopped:
	default:
		t.Fatal("shutdown returned before the dispatcher stopped")
	}
}

func TestWaitCronCardDispatcherGivesUpAtDeadline(t *testing.T) {
	prev := cardDispatcherStopTimeout
	cardDispatcherStopTimeout = 10 * time.Millisecond
	t.Cleanup(func() { cardDispatcherStopTimeout = prev })
	a := &app{cardDone: make(chan struct{})}
	start := time.Now()
	a.waitCronCardDispatcher()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("wait must honor its deadline, took %v", elapsed)
	}
}
