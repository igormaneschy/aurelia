package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newCancelCoalesceBridge(t *testing.T) *Bridge {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "cancel_coalesce.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	return newMockBridge(t, t.TempDir(), string(body))
}

func waitForControlSlotActive(t *testing.T, ctx context.Context, b *Bridge) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		b.mu.Lock()
		budget := b.streamBudget
		b.mu.Unlock()
		if budget != nil {
			budget.mu.Lock()
			active := budget.controlActive
			budget.mu.Unlock()
			if active > 0 {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("bridge never acquired the control slot: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitForBridgeCancelReservation(t *testing.T, ctx context.Context, b *Bridge, id string) bool {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		b.pendingMu.Lock()
		_, ok := b.canceling[id]
		b.pendingMu.Unlock()
		if ok {
			return true
		}
		select {
		case <-ctx.Done():
			t.Fatalf("request ID %s was never reserved for cancellation: %v", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

func TestCancelCoalescesWatcherAndProxySameTarget(t *testing.T) {
	b := newCancelCoalesceBridge(t)
	waitCtx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	const target = "defer-ack-query-1"

	ctx, cancel := context.WithCancel(waitCtx)
	events, err := b.Execute(ctx, Request{Command: "query", RequestID: target, Prompt: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev, ok := <-events:
		if !ok || ev.Type != "system" || ev.RequestID != target {
			t.Fatalf("first event = (%+v, open=%v), want system for %s", ev, ok, target)
		}
	case <-waitCtx.Done():
		t.Fatal("query did not start")
	}

	cancel()
	select {
	case ev, ok := <-events:
		if ok {
			t.Fatalf("expected stream to close on cancellation, got %+v", ev)
		}
	case <-waitCtx.Done():
		t.Fatal("stream did not close after context cancellation")
	}

	waitForControlSlotActive(t, waitCtx, b)
	waitForBridgeCancelReservation(t, waitCtx, b, target)
	watcherDone := make(chan error, 1)
	go func() { watcherDone <- b.CancelRequest(waitCtx, target) }()

	select {
	case err := <-watcherDone:
		t.Fatalf("concurrent CancelRequest returned before the deferred acknowledgement: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	b.pendingMu.Lock()
	_, reservedBeforeAck := b.canceling[target]
	b.pendingMu.Unlock()
	if !reservedBeforeAck {
		t.Fatal("reservation was released before the cancellation acknowledgement")
	}

	ev, err := b.ExecuteSync(waitCtx, Request{Command: "ping"})
	if err != nil {
		t.Fatalf("ping to release deferred acknowledgement: %v", err)
	}
	if !strings.Contains(ev.Content, "cancels="+target+"=1") {
		t.Fatalf("ping state = %q, want exactly one cancel for %s", ev.Content, target)
	}
	select {
	case err := <-watcherDone:
		if err != nil {
			t.Fatalf("CancelRequest() error after acknowledged coalesced cancel: %v", err)
		}
	case <-waitCtx.Done():
		t.Fatal("concurrent CancelRequest did not return after acknowledgement")
	}
	waitForBridgeReservationGone(t, waitCtx, b, target)
}

func TestCancelDoesNotCoalesceDistinctTargetsOrAbort(t *testing.T) {
	b := newCancelCoalesceBridge(t)
	waitCtx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()

	if err := b.CancelRequest(waitCtx, "target-a"); err != nil {
		t.Fatalf("CancelRequest(target-a) error: %v", err)
	}
	if err := b.CancelRequest(waitCtx, "target-b"); err != nil {
		t.Fatalf("CancelRequest(target-b) error: %v", err)
	}
	ev, err := b.ExecuteSync(waitCtx, Request{
		Command:         "abort",
		TargetRequestID: "abort-target",
		Options:         RequestOptions{ChatID: 42, ThreadID: 7, UserID: 9},
	})
	if err != nil {
		t.Fatalf("abort command error: %v", err)
	}
	if ev.Type != "result" {
		t.Fatalf("abort terminal = %+v, want result", ev)
	}

	state, err := b.ExecuteSync(waitCtx, Request{Command: "ping"})
	if err != nil {
		t.Fatalf("ping state error: %v", err)
	}
	wantCounts := "cancels=target-a=1,target-b=1 abort=processed"
	if state.Content != wantCounts {
		t.Fatalf("ping state = %q, want %q", state.Content, wantCounts)
	}
}
func waitForCancelFlightWaiters(t *testing.T, ctx context.Context, c *cancelCoalescer, key cancelFlightKey, want int) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		c.mu.Lock()
		flight := c.flights[key]
		waiters := 0
		if flight != nil {
			waiters = flight.waiters
		}
		c.mu.Unlock()
		if waiters >= want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("flight %+v never reached %d waiters (got %d): %v", key, want, waiters, ctx.Err())
		case <-ticker.C:
		}
	}
}

func cancelFlightCount(c *cancelCoalescer) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.flights)
}

func TestCancelDeadlineDoesNotBlockSharedSuccess(t *testing.T) {
	c := newCancelCoalescer()
	key := cancelFlightKey{generation: 1, target: "deadline-target"}
	started := make(chan struct{})
	release := make(chan error, 1)
	var calls atomic.Int32
	op := func(context.Context) error {
		calls.Add(1)
		close(started)
		return <-release
	}
	shortCtx, shortCancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer shortCancel()
	shortDone := make(chan error, 1)
	longDone := make(chan error, 1)
	go func() { shortDone <- c.do(shortCtx, key, op) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("flight operation did not start")
	}
	go func() { longDone <- c.do(context.Background(), key, op) }()
	waitForCancelFlightWaiters(t, t.Context(), c, key, 2)

	select {
	case err := <-shortDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("short waiter error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("short waiter did not return at its own deadline")
	}
	select {
	case err := <-longDone:
		t.Fatalf("long waiter returned before the shared acknowledgement: %v", err)
	default:
	}
	release <- nil
	select {
	case err := <-longDone:
		if err != nil {
			t.Fatalf("long waiter error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("long waiter did not receive the shared acknowledgement")
	}
	if calls.Load() != 1 {
		t.Fatalf("operation calls = %d, want 1", calls.Load())
	}
	if got := cancelFlightCount(c); got != 0 {
		t.Fatalf("flight map size after completion = %d, want 0", got)
	}
}

func TestCancelFailurePropagatesWithoutSuccess(t *testing.T) {
	c := newCancelCoalescer()
	key := cancelFlightKey{generation: 2, target: "failure-target"}
	started := make(chan struct{})
	release := make(chan error, 1)
	var calls atomic.Int32
	op := func(context.Context) error {
		calls.Add(1)
		close(started)
		return <-release
	}
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	go func() { firstDone <- c.do(context.Background(), key, op) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("flight operation did not start")
	}
	go func() { secondDone <- c.do(context.Background(), key, op) }()
	waitForCancelFlightWaiters(t, t.Context(), c, key, 2)

	rejection := errors.New("cancel rejected")
	release <- rejection
	for name, done := range map[string]<-chan error{"first": firstDone, "second": secondDone} {
		select {
		case err := <-done:
			if !errors.Is(err, rejection) {
				t.Fatalf("%s waiter error = %v, want rejection", name, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s waiter did not receive the shared failure", name)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("operation calls = %d, want 1", calls.Load())
	}
	if got := cancelFlightCount(c); got != 0 {
		t.Fatalf("flight map size after failure = %d, want 0", got)
	}
}

func TestCancelReuseRequiresNewFlight(t *testing.T) {
	c := newCancelCoalescer()
	key := cancelFlightKey{generation: 3, target: "reuse-target"}
	var calls atomic.Int32
	secondStarted := make(chan struct{})
	secondRelease := make(chan error, 1)
	op := func(context.Context) error {
		if calls.Add(1) == 1 {
			return nil
		}
		close(secondStarted)
		return <-secondRelease
	}
	if err := c.do(context.Background(), key, op); err != nil {
		t.Fatalf("first flight error = %v, want nil", err)
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- c.do(context.Background(), key, op) }()
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("second call inherited the completed flight instead of starting a new one")
	}
	select {
	case err := <-secondDone:
		t.Fatalf("second call returned before its own acknowledgement: %v", err)
	default:
	}
	secondRelease <- nil
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second flight error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("second flight did not complete")
	}
	if calls.Load() != 2 {
		t.Fatalf("operation calls = %d, want 2", calls.Load())
	}
}

func TestCancelTeardownReleasesWaitersWithError(t *testing.T) {
	c := newCancelCoalescer()
	key := cancelFlightKey{generation: 4, target: "teardown-target"}
	started := make(chan struct{})
	opReturned := make(chan struct{})
	release := make(chan error, 1)
	op := func(context.Context) error {
		close(started)
		defer close(opReturned)
		return <-release
	}
	waiterDone := make(chan error, 1)
	go func() { waiterDone <- c.do(context.Background(), key, op) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("flight operation did not start")
	}
	waitForCancelFlightWaiters(t, t.Context(), c, key, 1)

	c.invalidateAll(errCancelProcessGone)
	select {
	case err := <-waiterDone:
		if !errors.Is(err, errCancelProcessGone) {
			t.Fatalf("waiter error = %v, want errCancelProcessGone", err)
		}
	case <-time.After(time.Second):
		t.Fatal("teardown did not wake the waiter with an error")
	}
	if got := cancelFlightCount(c); got != 0 {
		t.Fatalf("flight map size after teardown = %d, want 0", got)
	}
	release <- nil
	select {
	case <-opReturned:
	case <-time.After(time.Second):
		t.Fatal("canceled flight operation did not return after teardown")
	}
}

func TestCancelCoalescerGenerationAndReuse(t *testing.T) {
	c := newCancelCoalescer()
	const target = "reused-target"
	oldKey := cancelFlightKey{generation: 10, target: target}
	newKey := cancelFlightKey{generation: 11, target: target}
	var calls atomic.Int32
	oldStarted := make(chan struct{})
	oldRelease := make(chan error, 1)
	newStarted := make(chan struct{})
	newRelease := make(chan error, 1)
	oldOp := func(context.Context) error {
		calls.Add(1)
		close(oldStarted)
		return <-oldRelease
	}
	newOp := func(context.Context) error {
		calls.Add(1)
		close(newStarted)
		return <-newRelease
	}
	oldDone := make(chan error, 1)
	go func() { oldDone <- c.do(context.Background(), oldKey, oldOp) }()
	select {
	case <-oldStarted:
	case <-time.After(time.Second):
		t.Fatal("old generation flight did not start")
	}
	newDone := make(chan error, 1)
	go func() { newDone <- c.do(context.Background(), newKey, newOp) }()
	select {
	case <-newStarted:
	case <-time.After(time.Second):
		t.Fatal("replacement generation inherited the old generation flight")
	}
	waitForCancelFlightWaiters(t, t.Context(), c, oldKey, 1)
	waitForCancelFlightWaiters(t, t.Context(), c, newKey, 1)

	c.invalidateGeneration(oldKey.generation, errCancelProcessGone)
	select {
	case err := <-oldDone:
		if !errors.Is(err, errCancelProcessGone) {
			t.Fatalf("old generation waiter error = %v, want errCancelProcessGone", err)
		}
	case <-time.After(time.Second):
		t.Fatal("old generation waiter was not woken")
	}
	select {
	case err := <-newDone:
		t.Fatalf("replacement generation waiter was affected by old teardown: %v", err)
	default:
	}
	newRelease <- nil
	select {
	case err := <-newDone:
		if err != nil {
			t.Fatalf("replacement generation error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("replacement generation did not complete")
	}
	oldRelease <- nil

	var reuseCalls atomic.Int32
	reuseOp := func(context.Context) error {
		reuseCalls.Add(1)
		return nil
	}
	if err := c.do(context.Background(), newKey, reuseOp); err != nil {
		t.Fatalf("reuse after success error = %v, want nil", err)
	}
	if reuseCalls.Load() != 1 {
		t.Fatalf("reuse operation calls = %d, want 1 (no cached success)", reuseCalls.Load())
	}
	if got := cancelFlightCount(c); got != 0 {
		t.Fatalf("flight map size after generation test = %d, want 0", got)
	}
}
