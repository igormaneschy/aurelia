package bridge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func waitForBridgePingContent(t *testing.T, ctx context.Context, b *Bridge, want string) string {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("bridge ping state never contained %q: %v", want, ctx.Err())
		case <-ticker.C:
			ev, err := b.ExecuteSync(ctx, Request{Command: "ping"})
			if err != nil {
				t.Fatalf("ping while waiting for %q: %v", want, err)
			}
			if strings.Contains(ev.Content, want) {
				return ev.Content
			}
		}
	}
}

func pingStateValue(content, prefix string) string {
	for _, field := range strings.Fields(content) {
		if value, ok := strings.CutPrefix(field, prefix); ok {
			return value
		}
	}
	return ""
}

func TestBridge_GetSessionStatsTimeoutReturnsContextErrorWithoutCancelAck(t *testing.T) {
	b := New("testdata", "stats_ignore_cancel.cjs")
	t.Cleanup(b.Stop)
	waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := b.Ping(waitCtx); err != nil {
		t.Fatalf("warm-up Ping() error: %v", err)
	}

	ctx, cancel := context.WithTimeout(waitCtx, 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	stats, err := b.GetSessionStats(ctx, RequestOptions{Resume: "/tmp/session.jsonl"})
	elapsed := time.Since(started)
	if stats != nil {
		t.Fatalf("GetSessionStats() stats = %+v, want nil", stats)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GetSessionStats() error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed >= time.Second {
		t.Fatalf("GetSessionStats() returned after %v, want prompt return without cancel ack", elapsed)
	}

	canceledContent := waitForBridgePingContent(t, waitCtx, b, "stats-canceled:")
	statsID := pingStateValue(canceledContent, "stats-canceled:")
	if statsID == "" {
		t.Fatalf("ping state %q has no canceled stats request id", canceledContent)
	}
	waitForBridgePingContent(t, waitCtx, b, "stats-late:"+statsID)

	if err := b.Ping(waitCtx); err != nil {
		t.Fatalf("Ping() after late result error: %v", err)
	}
	b.mu.Lock()
	b.pendingMu.Lock()
	_, statsStillPending := b.pending[statsID]
	reservation := b.canceling[statsID]
	lateTerminalObserved := reservation != nil && reservation.terminal
	b.pendingMu.Unlock()
	b.mu.Unlock()
	if statsStillPending {
		t.Fatalf("canceled stats request %s remained pending after late result", statsID)
	}
	if !lateTerminalObserved {
		t.Fatalf("late result for canceled stats request %s was not routed to its reservation", statsID)
	}
}

func TestBridge_GetSessionStatsExplicitCancelReturnsWithoutAckAndReservesID(t *testing.T) {
	b := New("testdata", "stats_ignore_cancel.cjs")
	t.Cleanup(b.Stop)
	waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(waitCtx)
	defer cancel()
	const requestID = "stats-cancel-explicit"

	events, err := b.Execute(ctx, Request{
		Command:   "get-session-stats",
		RequestID: requestID,
		Options:   RequestOptions{Resume: "/tmp/session.jsonl"},
	})
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	select {
	case ev, ok := <-events:
		if !ok || ev.Type != "system" || ev.RequestID != requestID {
			t.Fatalf("first event = (%+v, open=%v), want system for %s", ev, ok, requestID)
		}
	case <-waitCtx.Done():
		t.Fatal("stats request did not start")
	}

	cancel()
	select {
	case ev, ok := <-events:
		if ok {
			t.Fatalf("expected stream to close on cancellation, got event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation waited for an acknowledgement from the bridge")
	}

	waitForBridgePingContent(t, waitCtx, b, "stats-canceled:"+requestID)
	reuseCtx, reuseCancel := context.WithTimeout(waitCtx, time.Second)
	defer reuseCancel()
	if _, err := b.Execute(reuseCtx, Request{
		Command:   "get-session-stats",
		RequestID: requestID,
	}); err == nil || !strings.Contains(err.Error(), "duplicate pending request_id") {
		t.Fatalf("immediate reuse error = %v, want duplicate pending request_id", err)
	}

	waitForBridgePingContent(t, waitCtx, b, "stats-late:"+requestID)
	if ev, ok := <-events; ok {
		t.Fatalf("late result delivered after cancellation: %+v", ev)
	}
	if _, err := b.Execute(reuseCtx, Request{
		Command:   "get-session-stats",
		RequestID: requestID,
	}); err == nil || !strings.Contains(err.Error(), "duplicate pending request_id") {
		t.Fatalf("reuse after late result error = %v, want duplicate pending request_id until cancel resolves", err)
	}
}

func waitForBridgeReservationGone(t *testing.T, ctx context.Context, b *Bridge, id string) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		b.pendingMu.Lock()
		_, pending := b.pending[id]
		_, canceling := b.canceling[id]
		b.pendingMu.Unlock()
		if !pending && !canceling {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("request ID %s was not released: %v", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

const statsCancelAckMockJS = `
const readline = require('node:readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
let statsCalls = 0;
let cancelAcked = '';
rl.on('line', (line) => {
    const req = JSON.parse(line);
    const rid = req.request_id || '';
    const emit = (event, fields) => {
        process.stdout.write(JSON.stringify({ event, request_id: rid, ...fields }) + '\n');
    };
    switch (req.command) {
        case 'ping':
            emit('pong', { content: cancelAcked ? 'canceled:' + cancelAcked : 'idle' });
            break;
        case 'get-session-stats':
            statsCalls += 1;
            if (statsCalls === 1) {
                emit('system', {});
            } else {
                emit('result', { content: JSON.stringify({ session_id: 'successor' }) });
            }
            break;
        case 'cancel':
            if (req.target_request_id === 'stats-reuse') {
                cancelAcked = 'stats-reuse';
                emit('result', { content: 'request stats-reuse canceled' });
            }
            break;
    }
});
rl.on('close', () => process.exit(0));
`

func awaitStatsSystemEvent(t *testing.T, ctx context.Context, events <-chan Event, requestID string) {
	t.Helper()
	select {
	case ev, ok := <-events:
		if !ok || ev.Type != "system" || ev.RequestID != requestID {
			t.Fatalf("first event = (%+v, open=%v), want system for %s", ev, ok, requestID)
		}
	case <-ctx.Done():
		t.Fatal("stats request did not start")
	}
}

func waitStatsStreamClosedOnCancel(t *testing.T, events <-chan Event) {
	t.Helper()
	select {
	case ev, ok := <-events:
		if ok {
			t.Fatalf("expected stream to close on cancellation, got event %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation waited for an acknowledgement from the bridge")
	}
}

func reuseStatsAfterConfirmedCancel(t *testing.T, ctx context.Context, b *Bridge, requestID string) {
	t.Helper()
	reuseCtx, reuseCancel := context.WithTimeout(ctx, time.Second)
	defer reuseCancel()
	reusedEvents, err := b.Execute(reuseCtx, Request{
		Command:   "get-session-stats",
		RequestID: requestID,
		Options:   RequestOptions{Resume: "/tmp/successor.jsonl"},
	})
	if err != nil {
		t.Fatalf("reuse after confirmed cancel error: %v", err)
	}
	gotResult := false
	for ev := range reusedEvents {
		if ev.Type == "error" {
			t.Fatalf("reused request error: %+v", ev)
		}
		if ev.Type == "result" && strings.Contains(ev.Content, "successor") {
			gotResult = true
		}
	}
	if !gotResult {
		t.Fatal("reused request did not receive its own result")
	}
}

func TestBridge_GetSessionStatsCancelAckReleasesIDWithoutTerminalAndAllowsReuse(t *testing.T) {
	b := newMockBridge(t, t.TempDir(), statsCancelAckMockJS)
	waitCtx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(waitCtx)
	defer cancel()
	const requestID = "stats-reuse"

	events, err := b.Execute(ctx, Request{
		Command:   "get-session-stats",
		RequestID: requestID,
		Options:   RequestOptions{Resume: "/tmp/session.jsonl"},
	})
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	awaitStatsSystemEvent(t, waitCtx, events, requestID)
	cancel()
	waitStatsStreamClosedOnCancel(t, events)
	ackStarted := time.Now()
	waitForBridgeReservationGone(t, waitCtx, b, requestID)
	if elapsed := time.Since(ackStarted); elapsed >= time.Second {
		t.Fatalf("cancel confirmation took %v, want prompt ack release without terminal", elapsed)
	}
	waitForBridgePingContent(t, waitCtx, b, "canceled:"+requestID)
	reuseStatsAfterConfirmedCancel(t, waitCtx, b, requestID)
}

func TestCancellationReservationIdentityProtectsSuccessor(t *testing.T) {
	b := New("", "")
	const id = "stats-reserved"
	oldReservation := &cancelReservation{}
	b.canceling = map[string]*cancelReservation{id: oldReservation}

	b.completeCancellation(id, oldReservation, true)
	b.pendingMu.Lock()
	_, confirmedStillReserved := b.canceling[id]
	b.pendingMu.Unlock()
	if confirmedStillReserved {
		t.Fatal("confirmed cancellation did not release its reservation")
	}

	successor := &cancelReservation{}
	b.pendingMu.Lock()
	b.canceling[id] = successor
	b.pendingMu.Unlock()
	b.completeCancellation(id, oldReservation, true)
	b.pendingMu.Lock()
	retained := b.canceling[id] == successor
	b.pendingMu.Unlock()
	if !retained {
		t.Fatal("stale cancellation completion deleted the successor reservation")
	}

	b.completeCancellation(id, successor, false)
	b.pendingMu.Lock()
	_, unconfirmedRetained := b.canceling[id]
	finished := successor.finished
	b.pendingMu.Unlock()
	if !unconfirmedRetained || !finished {
		t.Fatalf("unconfirmed reservation retained=%v finished=%v, want retained until terminal", unconfirmedRetained, finished)
	}

	successor.terminal = true
	b.completeCancellation(id, successor, false)
	b.pendingMu.Lock()
	_, terminalRetained := b.canceling[id]
	b.pendingMu.Unlock()
	if terminalRetained {
		t.Fatal("unconfirmed reservation was not released after terminal settled")
	}
}
