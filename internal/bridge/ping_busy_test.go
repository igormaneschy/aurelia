package bridge

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The probe slot is occupied directly through the stream budget, so the test
// controls exactly when the slot is free. The release timer is well past the
// old three-attempt window (about 20 ms), so the test fails with that code.

func TestPingWaitsForBusyProbeSlotRelease(t *testing.T) {
	b := New("testdata", "cancel_bridge.cjs")
	b.streamBudget = newAggregateStreamBudget()
	t.Cleanup(b.Stop)
	if !b.streamBudget.acquireProbe() {
		t.Fatal("could not occupy the probe slot")
	}
	time.AfterFunc(100*time.Millisecond, b.streamBudget.releaseProbeStream)
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("Ping while the probe slot was busy: %v", err)
	}
}

func TestPingReturnsAtDeadlineWhileProbeSlotStaysBusy(t *testing.T) {
	b := New("testdata", "cancel_bridge.cjs")
	b.streamBudget = newAggregateStreamBudget()
	t.Cleanup(b.Stop)
	if !b.streamBudget.acquireProbe() {
		t.Fatal("could not occupy the probe slot")
	}
	ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	err := b.Ping(ctx)
	if ctx.Err() == nil {
		t.Fatalf("Ping returned before its deadline: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errTooManyStreams) {
		t.Fatalf("Ping error = %v, want both the deadline and the busy-slot cause", err)
	}
}

func TestPingCancelledWhileProbeSlotBusyReturnsPromptly(t *testing.T) {
	b := New("testdata", "cancel_bridge.cjs")
	b.streamBudget = newAggregateStreamBudget()
	t.Cleanup(b.Stop)
	if !b.streamBudget.acquireProbe() {
		t.Fatal("could not occupy the probe slot")
	}
	t.Cleanup(b.streamBudget.releaseProbeStream)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- b.Ping(ctx) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Ping error = %v, want the context.Canceled cause", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Ping did not return after its context was cancelled")
	}
}

func TestPingWithoutDeadlineIsBoundedWhileProbeSlotBusy(t *testing.T) {
	previous := pingDefaultBusyWait
	pingDefaultBusyWait = 50 * time.Millisecond
	t.Cleanup(func() { pingDefaultBusyWait = previous })
	b := New("testdata", "cancel_bridge.cjs")
	b.streamBudget = newAggregateStreamBudget()
	t.Cleanup(b.Stop)
	if !b.streamBudget.acquireProbe() {
		t.Fatal("could not occupy the probe slot")
	}
	done := make(chan error, 1)
	go func() { done <- b.Ping(context.Background()) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errTooManyStreams) {
			t.Fatalf("Ping error = %v, want the bound and the busy-slot cause", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ping without a deadline never returned while the probe slot stayed busy")
	}
}

// The holder's first ping is never answered. Only its own deadline ends it. That
// must free the probe slot, so a Ping that waited behind it succeeds afterwards.
func TestPingObtainsProbeSlotWhenHolderDeadlineEnds(t *testing.T) {
	b := New("testdata", "probe_hold.cjs")
	t.Cleanup(b.Stop)
	holderCtx, stopHolder := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stopHolder()
	events, err := b.Execute(holderCtx, Request{Command: "ping"})
	if err != nil {
		t.Fatalf("hold the probe slot: %v", err)
	}
	waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := b.Ping(waitCtx); err != nil {
		t.Fatalf("Ping behind the holder: %v", err)
	}
	if holderCtx.Err() == nil {
		t.Fatal("Ping got the slot before the holder's deadline ended")
	}
	drained := make(chan struct{})
	go func() {
		for range events {
		}
		close(drained)
	}()
	select {
	case <-drained:
	case <-waitCtx.Done():
		t.Fatal("the holder's event stream did not close at its deadline")
	}
}
