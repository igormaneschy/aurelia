package main

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/localrun"
)

type lockedEmit struct {
	mu     sync.Mutex
	events []ipc.IPCEvent
}

func (e *lockedEmit) emit(event ipc.IPCEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
	return nil
}

func (e *lockedEmit) snapshot() []ipc.IPCEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]ipc.IPCEvent(nil), e.events...)
}

func startBlockingRun(t *testing.T, a *app, chatID int64) (*localrun.Run, chan struct{}) {
	t.Helper()
	started := make(chan struct{})
	release := make(chan struct{})
	run, err := a.localRuns.Start(localrun.StartOptions{
		ChatID: chatID,
		UserID: tuiPersonaUserID(a),
		Execute: func(ctx context.Context, _ *localrun.Output) (func(), error) {
			close(started)
			select {
			case <-release:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("run did not start")
	}
	return run, release
}

func waitForRun(t *testing.T, run *localrun.Run) {
	t.Helper()
	select {
	case <-run.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("run did not finish")
	}
}

func TestTUIRunList(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	run, release := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	defer func() {
		close(release)
		waitForRun(t, run)
	}()

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	if err := handler(ctx, ipc.IPCMessage{
		Type:   ipc.MsgTypeRunList,
		ChatID: ipc.ReservedTUIChatID,
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}

	events := emitter.snapshot()
	if len(events) != 3 {
		t.Fatalf("got %d events, want ack + run_list + stream_end", len(events))
	}
	if events[1].Type != ipc.EventTypeRunList {
		t.Fatalf("event[1] type = %q, want run_list", events[1].Type)
	}
	var runs []ipc.RunInfo
	if err := json.Unmarshal([]byte(events[1].Body), &runs); err != nil {
		t.Fatalf("decode run_list: %v", err)
	}
	if len(runs) != 1 || runs[0].RunID != run.ID {
		t.Fatalf("run list = %#v, want run %s", runs, run.ID)
	}
}

func TestTUIRunCancel(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	run, release := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	defer close(release)

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	if err := handler(ctx, ipc.IPCMessage{
		Type:   ipc.MsgTypeRunCancel,
		ChatID: ipc.ReservedTUIChatID,
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}
	waitForRun(t, run)
	if got := run.State(); got != localrun.StateCancelled {
		t.Fatalf("run state = %q, want cancelled", got)
	}

	events := emitter.snapshot()
	if len(events) != 3 || events[1].Type != ipc.EventTypeMessage {
		t.Fatalf("events = %#v, want ack + message + stream_end", events)
	}
}

func TestTUIRunCancelIsScoped(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	run1, release1 := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	run2, release2 := startBlockingRun(t, a, ipc.ReservedTUIChatID-1)
	defer func() {
		close(release1)
		close(release2)
		waitForRun(t, run1)
		waitForRun(t, run2)
	}()

	handler := makeTUIHandler(a)
	emitter := &lockedEmit{}
	if err := handler(ctx, ipc.IPCMessage{
		Type:   ipc.MsgTypeRunCancel,
		ChatID: ipc.ReservedTUIChatID,
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}
	waitForRun(t, run1)
	if run2.IsTerminal() {
		t.Fatal("cancelling one session affected another")
	}
}

func TestTUIRunAttach(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	release := make(chan struct{})
	run, err := a.localRuns.Start(localrun.StartOptions{
		ChatID: ipc.ReservedTUIChatID,
		Execute: func(_ context.Context, out *localrun.Output) (func(), error) {
			_, _ = out.SendText(ipc.ReservedTUIChatID, 0, "hello")
			<-release
			_, _ = out.SendReply(ipc.ReservedTUIChatID, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		select {
		case <-run.Done():
		default:
			close(release)
			waitForRun(t, run)
		}
	}()

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	done := make(chan error, 1)
	go func() {
		done <- handler(ctx, ipc.IPCMessage{
			Type:   ipc.MsgTypeRunAttach,
			ChatID: ipc.ReservedTUIChatID,
			RunID:  run.ID,
		}, emitter.emit)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		events := emitter.snapshot()
		if len(events) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("attach did not stream the buffered event")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("handler: %v", err)
	}

	events := emitter.snapshot()
	if len(events) < 4 {
		t.Fatalf("got %d events, want ack + chunk + message + terminal", len(events))
	}
	if events[len(events)-1].Type != ipc.EventTypeStreamEnd {
		t.Fatalf("last event = %q, want stream_end", events[len(events)-1].Type)
	}
}

func TestTUIRunSurvivesDisconnect(t *testing.T) {
	a, _, cleanup := testApp(t)
	defer cleanup()

	run, release := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	defer func() {
		close(release)
		waitForRun(t, run)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	attachDone := make(chan error, 1)
	go func() {
		attachDone <- a.localRuns.Attach(ctx, ipc.ReservedTUIChatID, run.ID, 0, func(ipc.IPCEvent) error { return nil })
	}()
	cancel()
	if err := <-attachDone; err != nil && err != context.Canceled {
		t.Fatalf("Attach: %v", err)
	}
	if run.IsTerminal() {
		t.Fatal("run terminated when the client disconnected")
	}
}

func TestTUILegacyDisconnectCancels(t *testing.T) {
	a, _, cleanup := testApp(t)
	defer cleanup()

	run, release := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	defer func() {
		close(release)
		waitForRun(t, run)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- attachLocalRun(ctx, a, ipc.IPCMessage{}, run, func(ipc.IPCEvent) error { return nil })
	}()
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("attachLocalRun: %v", err)
	}
	waitForRun(t, run)
	if got := run.State(); got != localrun.StateCancelled {
		t.Fatalf("run state = %q, want cancelled for legacy client", got)
	}
}

func TestTUIResetCancelsOnlyTargetSession(t *testing.T) {
	a, _, cleanup := testApp(t)
	defer cleanup()

	run1, release1 := startBlockingRun(t, a, ipc.ReservedTUIChatID)
	run2, release2 := startBlockingRun(t, a, ipc.ReservedTUIChatID-1)
	defer func() {
		close(release1)
		close(release2)
		waitForRun(t, run1)
		waitForRun(t, run2)
	}()

	handleTUIReset(a, ipc.ReservedTUIChatID, 0, 0)
	waitForRun(t, run1)
	if run2.IsTerminal() {
		t.Fatal("reset cancelled another session's run")
	}
}
