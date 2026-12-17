package pipeline

import (
	"context"
	"sync"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

type recordedAbortRequests struct {
	mu       sync.Mutex
	requests []bridge.Request
}

func (r *recordedAbortRequests) hook() func(context.Context, bridge.Request) (*bridge.Event, error) {
	return func(_ context.Context, req bridge.Request) (*bridge.Event, error) {
		r.mu.Lock()
		r.requests = append(r.requests, req)
		r.mu.Unlock()
		return &bridge.Event{Type: "result", Content: "session aborted"}, nil
	}
}

func (r *recordedAbortRequests) list() []bridge.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]bridge.Request, len(r.requests))
	copy(out, r.requests)
	return out
}

func TestCancelAbortTargetsOriginalRequestID(t *testing.T) {
	const chatID, threadID, userID = int64(42), 7, int64(100)
	var recorded recordedAbortRequests
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}, testBridgeExecuteSync: recorded.hook()}
	run := newActiveRun()
	run.requestID = "run-original-A"
	canceled := false
	run.cancel = func() { canceled = true }
	s.activeSessions.Store(sessionKey(chatID, threadID, userID), run)

	if !s.Cancel(chatID, threadID, userID) {
		t.Fatal("Cancel() = false, want true for active run")
	}
	if !canceled {
		t.Fatal("Cancel() did not cancel the local run")
	}
	requests := recorded.list()
	if len(requests) != 1 {
		t.Fatalf("abort requests = %d, want 1", len(requests))
	}
	req := requests[0]
	if req.Command != "abort" || req.TargetRequestID != "run-original-A" {
		t.Fatalf("abort request = %+v, want abort targeting original run ID", req)
	}
	if req.RequestID == req.TargetRequestID {
		t.Fatalf("abort command request_id = %q must differ from target %q", req.RequestID, req.TargetRequestID)
	}
	if req.Options.ChatID != chatID || req.Options.ThreadID != threadID || req.Options.UserID != userID {
		t.Fatalf("abort options = %+v, want chat/thread/user scope", req.Options)
	}
}

func TestCancelAllForUserAbortTargetsOriginalRequestIDs(t *testing.T) {
	const userID = int64(100)
	const otherUserID = int64(200)
	var recorded recordedAbortRequests
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}, testBridgeExecuteSync: recorded.hook()}
	runA1 := newActiveRun()
	runA1.requestID = "run-A1"
	runA1.cancel = func() {}
	runA2 := newActiveRun()
	runA2.requestID = "run-A2"
	runA2.cancel = func() {}
	runOther := newActiveRun()
	runOther.requestID = "run-other"
	otherCanceled := false
	runOther.cancel = func() { otherCanceled = true }
	s.activeSessions.Store(sessionKey(1, 0, userID), runA1)
	s.activeSessions.Store(sessionKey(2, 3, userID), runA2)
	s.activeSessions.Store(sessionKey(1, 0, otherUserID), runOther)

	if !s.CancelAllForUser(userID) {
		t.Fatal("CancelAllForUser() = false, want true")
	}
	if otherCanceled {
		t.Fatal("CancelAllForUser canceled another user's run")
	}
	requests := recorded.list()
	if len(requests) != 2 {
		t.Fatalf("abort requests = %d, want 2", len(requests))
	}
	targets := map[string]bool{}
	for _, req := range requests {
		if req.Command != "abort" {
			t.Fatalf("request command = %q, want abort", req.Command)
		}
		if req.TargetRequestID == "" {
			t.Fatalf("abort request %+v missing target_request_id", req)
		}
		targets[req.TargetRequestID] = true
	}
	if !targets["run-A1"] || !targets["run-A2"] || len(targets) != 2 {
		t.Fatalf("abort targets = %v, want run-A1 and run-A2", targets)
	}
	if _, ok := s.activeSessions.Load(sessionKey(1, 0, otherUserID)); !ok {
		t.Fatal("another user's run was removed from activeSessions")
	}
}

func TestCancelWithoutKnownRequestIDSkipsChatWideAbort(t *testing.T) {
	const chatID, threadID, userID = int64(43), 0, int64(101)
	var recorded recordedAbortRequests
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}, testBridgeExecuteSync: recorded.hook()}
	run := newActiveRun()
	canceled := false
	run.cancel = func() { canceled = true }
	s.activeSessions.Store(sessionKey(chatID, threadID, userID), run)

	if !s.Cancel(chatID, threadID, userID) {
		t.Fatal("Cancel() before request ID publish = false, want true local cancellation")
	}
	if !canceled {
		t.Fatal("Cancel() did not cancel the local run")
	}
	if got := len(recorded.list()); got != 0 {
		t.Fatalf("abort requests = %d, want 0 when original request ID is unknown", got)
	}
}

func TestConcurrentCancelAbortTargetsOriginalRequestID(t *testing.T) {
	const chatID, threadID, userID = int64(44), 0, int64(102)
	var recorded recordedAbortRequests
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}, testBridgeExecuteSync: recorded.hook()}
	run := newActiveRun()
	run.requestID = "run-concurrent-A"
	canceled := false
	run.cancel = func() { canceled = true }
	s.activeSessions.Store(sessionKey(chatID, threadID, userID), run)

	if err := s.process(chatID, threadID, 77, "para", nil, userID, true, "", ""); err != nil {
		t.Fatalf("process(concurrentCancel) error = %v", err)
	}
	if !canceled {
		t.Fatal("concurrentCancel did not cancel the local run")
	}
	requests := recorded.list()
	if len(requests) != 1 {
		t.Fatalf("abort requests = %d, want 1", len(requests))
	}
	if requests[0].Command != "abort" || requests[0].TargetRequestID != "run-concurrent-A" {
		t.Fatalf("abort request = %+v, want abort targeting original run ID", requests[0])
	}
}

func TestSetActiveRunRequestIDUpdatesOwnedTargetOnly(t *testing.T) {
	const chatID, threadID, userID = int64(45), 0, int64(103)
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}}
	owner := newActiveRun()
	owner.requestID = "run-initial"
	s.activeSessions.Store(sessionKey(chatID, threadID, userID), owner)
	if !s.setActiveRunRequestID(chatID, threadID, userID, owner, "retry-fresh") {
		t.Fatal("setActiveRunRequestID() = false for active owner")
	}
	if got := abortTargetForValue(owner); got != "retry-fresh" {
		t.Fatalf("active abort target = %q, want retry-fresh", got)
	}
	other := newActiveRun()
	other.requestID = "other-run"
	if s.setActiveRunRequestID(chatID, threadID, userID, other, "other-target") {
		t.Fatal("setActiveRunRequestID() updated a non-owner")
	}
	if got := abortTargetForValue(other); got != "other-run" {
		t.Fatalf("non-owner target changed to %q", got)
	}
	markRunSuperseded(owner)
	if s.setActiveRunRequestID(chatID, threadID, userID, owner, "late-target") {
		t.Fatal("setActiveRunRequestID() updated a superseded owner")
	}
}
