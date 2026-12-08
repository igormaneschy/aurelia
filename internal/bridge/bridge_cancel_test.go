package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestExecuteCancellationSendsCancelRequest(t *testing.T) {
	b := New("testdata", "cancel_bridge.cjs")
	t.Cleanup(b.Stop)
	waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(waitCtx)
	defer cancel()

	events, err := b.Execute(ctx, Request{Command: "query", Prompt: "hold"})
	if err != nil {
		t.Fatal(err)
	}
	var started Event
	select {
	case started = <-events:
		if started.Type != "system" || started.RequestID == "" {
			t.Fatalf("expected start event and generated request ID, got %+v", started)
		}
	case <-waitCtx.Done():
		t.Fatal("query did not start")
	}
	cancel()
	select {
	case _, open := <-events:
		if open {
			t.Fatal("expected the event stream to close on cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation waited for an acknowledgement from the bridge")
	}
	waitForBridgeTestState(t, waitCtx, b, "canceled:"+started.RequestID)
}

func TestExecuteSyncReturnsContextError(t *testing.T) {
	for _, prompt := range []string{"silent", "with-partial-event"} {
		t.Run(prompt, func(t *testing.T) {
			b := New("testdata", "cancel_bridge.cjs")
			t.Cleanup(b.Stop)
			waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			ctx, cancel := context.WithCancel(waitCtx)
			defer cancel()
			const requestID = "sync-cancel"
			type syncResult struct {
				event *Event
				err   error
			}
			result := make(chan syncResult, 1)
			go func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("ExecuteSync panicked: %v", r)
						close(result)
					}
				}()
				ev, err := b.ExecuteSync(ctx, Request{Command: "query", RequestID: requestID, Prompt: prompt})
				result <- syncResult{event: ev, err: err}
			}()

			waitForBridgeTestState(t, waitCtx, b, "active:"+requestID)
			cancel()
			select {
			case got := <-result:
				if got.event != nil || !errors.Is(got.err, context.Canceled) {
					t.Fatalf("ExecuteSync() = (%+v, %v), want no event and context.Canceled", got.event, got.err)
				}
			case <-waitCtx.Done():
				t.Fatal("ExecuteSync did not return after cancellation")
			}
		})
	}
}

func TestDetachedCancelWriteDeadline(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if err := writer.SetWriteDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(make([]byte, 2<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("filling pipe: got %v, want deadline exceeded", err)
	}
	if err := writer.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}

	process := &exec.Cmd{}
	b := &Bridge{started: true, cmd: process, stdin: writer}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	// Close the pipe on regression so a missing write deadline cannot hang tests.
	watchdog := time.AfterFunc(2*time.Second, func() { _ = writer.Close() })
	defer watchdog.Stop()
	if err := b.writeRequest(ctx, process, true, []byte(`{"command":"cancel"}`)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("blocked cancellation write: got %v, want deadline exceeded", err)
	}
}

func TestBridgeCancelRequiresTerminalAcknowledgement(t *testing.T) {
	b := newMockBridge(t, t.TempDir(), `
const rl = require('node:readline').createInterface({input: process.stdin});
rl.once('line', (line) => {
    const req = JSON.parse(line);
    process.stdout.write(JSON.stringify({event: 'system', request_id: req.request_id}) + '\n', () => process.exit(0));
});
`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := b.CancelRequest(ctx, "query-1"); err == nil || !strings.Contains(err.Error(), "expected result") {
		t.Fatalf("CancelRequest() = %v, want missing acknowledgement error", err)
	}
}

func TestCanceledRequestIDWaitsForTerminalAndCancelAttempt(t *testing.T) {
	for _, first := range []string{"failed-cancel", "terminal-event"} {
		t.Run(first, func(t *testing.T) {
			b := New("", "")
			child := &exec.Cmd{}
			b.cmd, b.started = child, true
			req := Request{Command: "query", RequestID: "retired-id"}
			if !b.streamBudget.acquire() {
				t.Fatal("could not acquire stream budget")
			}
			stream := newRequestStream(eventChannelBuffer, b.streamBudget)
			if err := b.registerPending(child, req, stream); err != nil {
				t.Fatal(err)
			}
			reservation := b.detachPending(req.RequestID, stream, true)
			if reservation == nil {
				t.Fatal("detached query's ID was not reserved")
			}

			terminal := func() {
				if got := b.streamForEvent(child, req.RequestID, true); got != nil {
					t.Fatal("late terminal event routed to a detached query")
				}
			}
			failedCancel := func() { b.completeCancellation(req.RequestID, reservation, false) }
			steps := []func(){failedCancel, terminal}
			if first == "terminal-event" {
				steps[0], steps[1] = steps[1], steps[0]
			}
			steps[0]()
			if err := b.registerPending(child, req, stream); err == nil {
				t.Fatal("request ID became reusable before both cancellation and terminal event settled")
			}
			steps[1]()
			if err := b.registerPending(child, req, stream); err != nil {
				t.Fatalf("request ID should be reusable after terminal event and cancel attempt: %v", err)
			}
		})
	}
}

func TestOldBridgeChildCannotChangeReplacementStreams(t *testing.T) {
	b := New("", "")
	oldChild, replacement := &exec.Cmd{}, &exec.Cmd{}
	b.cmd, b.started = replacement, true
	req := Request{Command: "query", RequestID: "reused-id"}
	b.streamBudget.acquire()
	stream := newRequestStream(eventChannelBuffer, b.streamBudget)
	defer stream.close()
	if err := b.registerPending(oldChild, req, stream); !errors.Is(err, errCancelProcessGone) {
		t.Fatalf("old child registration error = %v, want process gone", err)
	}
	if err := b.registerPending(replacement, req, stream); err != nil {
		t.Fatal(err)
	}

	lateResult := strings.NewReader("{\"event\":\"result\",\"request_id\":\"reused-id\"}\n")
	b.readLoop(oldChild, lateResult, make(chan struct{}))
	select {
	case ev, open := <-stream.ch:
		t.Fatalf("old reader touched replacement stream: event=%+v open=%v", ev, open)
	default:
	}
	if !b.started || b.streamForEvent(replacement, req.RequestID, false) != stream {
		t.Fatal("replacement child lost its pending stream when the old reader exited")
	}
}

func waitForBridgeTestState(t *testing.T, ctx context.Context, b *Bridge, want string) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("bridge did not report %q: %v", want, ctx.Err())
		case <-ticker.C:
			ev, err := b.ExecuteSync(ctx, Request{Command: "ping"})
			if err != nil {
				t.Fatal(err)
			}
			if ev.Content == want {
				return
			}
		}
	}
}
