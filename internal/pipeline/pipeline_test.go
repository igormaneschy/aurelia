package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/session"
)

// newEnqueueTestService builds a Service whose synchronous bridge commands
// are served by syncFn, for exercising concurrentEnqueueFollowUp.
func newEnqueueTestService(syncFn func(ctx context.Context, req bridge.Request) (*bridge.Event, error)) *Service {
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}}
	s.testBridgeExecuteSync = syncFn
	return s
}

// sentQueueConfirm reports whether any sent text claims the follow-up queue.
func sentQueueConfirm(fo *fakeOutput) bool {
	fo.mu.Lock()
	defer fo.mu.Unlock()
	for _, txt := range fo.sentTexts {
		if strings.Contains(txt, "Adicionado à fila") {
			return true
		}
	}
	return false
}

func TestConcurrentEnqueue_QueuedFollowUpConfirms(t *testing.T) {
	var seen bridge.Request
	s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
		seen = req
		return &bridge.Event{Type: "result", Content: "follow-up queued", FollowUpStatus: bridge.FollowUpStatusQueued}, nil
	})

	err := s.concurrentEnqueueFollowUp(1, 0, 42, "more context", nil, 7, "", "")
	if err != nil {
		t.Fatalf("queued follow-up error = %v, want nil", err)
	}
	if seen.Command != "follow-up" || seen.Prompt != "more context" || seen.TargetRequestID != "" {
		t.Fatalf("bridge request = %+v, want an untargeted follow-up with the text", seen)
	}

	fo := s.output.(*fakeOutput)
	if !sentQueueConfirm(fo) {
		t.Fatal("a bridge-confirmed queue must keep the queue acknowledgement text")
	}
	fo.mu.Lock()
	confirmed := fo.confirmCalled
	fo.mu.Unlock()
	if !confirmed {
		t.Fatal("a bridge-confirmed queue must confirm the message")
	}
}

func TestConcurrentEnqueueNoActiveSession(t *testing.T) {
	s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
		return &bridge.Event{
			Type:           "result",
			Content:        "no active session",
			FollowUpStatus: bridge.FollowUpStatusNoActiveSession,
		}, nil
	})

	err := s.concurrentEnqueueFollowUp(1, 0, 42, "late message", nil, 7, "", "")
	if !errors.Is(err, ErrNoActiveSession) {
		t.Fatalf("error = %v, want ErrNoActiveSession", err)
	}

	fo := s.output.(*fakeOutput)
	if sentQueueConfirm(fo) {
		t.Fatal("no active session must never send the queue confirmation text")
	}
	fo.mu.Lock()
	texts := append([]string(nil), fo.sentTexts...)
	confirmed := fo.confirmCalled
	fo.mu.Unlock()
	if confirmed {
		t.Fatal("no active session must not confirm the message as queued")
	}
	if len(texts) != 1 || !strings.Contains(texts[0], "Reenvie") {
		t.Fatalf("notice = %q, want a single actionable resend hint", texts)
	}
}

// A bridge without the typed field must not be able to make the prose alone
// confirm a queue (design D4 conservative compatibility).
func TestConcurrentEnqueue_LegacyNoSessionProseNeverConfirms(t *testing.T) {
	s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
		return &bridge.Event{Type: "result", Content: "no active session"}, nil
	})

	err := s.concurrentEnqueueFollowUp(1, 0, 42, "late message", nil, 7, "", "")
	if !errors.Is(err, ErrNoActiveSession) {
		t.Fatalf("error = %v, want ErrNoActiveSession for legacy prose", err)
	}

	fo := s.output.(*fakeOutput)
	if sentQueueConfirm(fo) {
		t.Fatal("legacy no-active-session prose must not produce queue text")
	}
	fo.mu.Lock()
	confirmed := fo.confirmCalled
	fo.mu.Unlock()
	if confirmed {
		t.Fatal("legacy no-active-session prose must not confirm the message")
	}
}

func TestConcurrentEnqueue_ErrorEventNeverConfirms(t *testing.T) {
	s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
		return &bridge.Event{Type: "error", Message: "document target session or project changed; resend the document"}, nil
	})

	err := s.concurrentEnqueueFollowUp(1, 0, 42, "late message", nil, 7, "", "")
	if err != nil {
		t.Fatalf("text follow-up error event should be surfaced as a notice, got %v", err)
	}

	fo := s.output.(*fakeOutput)
	if sentQueueConfirm(fo) {
		t.Fatal("an error event must never produce queue text")
	}
	fo.mu.Lock()
	confirmed := fo.confirmCalled
	fo.mu.Unlock()
	if confirmed {
		t.Fatal("an error event must not confirm the message as queued")
	}
}

// A queued status whose content is not the queue acknowledgement is not a
// confirmation: the typed field alone is never enough.
func TestConcurrentEnqueue_QueuedStatusWithWrongContentNeverConfirms(t *testing.T) {
	s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
		return &bridge.Event{Type: "result", Content: "queued?", FollowUpStatus: bridge.FollowUpStatusQueued}, nil
	})

	err := s.concurrentEnqueueFollowUp(1, 0, 42, "late message", nil, 7, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	fo := s.output.(*fakeOutput)
	if sentQueueConfirm(fo) {
		t.Fatal("incompatible content must never produce queue text")
	}
	fo.mu.Lock()
	confirmed := fo.confirmCalled
	fo.mu.Unlock()
	if confirmed {
		t.Fatal("incompatible content must not confirm the message")
	}
}

// TestDocumentFollowUp pins the document-targeted contract (task 3.5): a
// document follow-up that fails (or finds no session) returns the document
// error and never sends a queue confirmation.
func TestDocumentFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response *bridge.Event
		err      error
		wantErr  string
	}{
		{
			name:     "error event",
			response: &bridge.Event{Type: "error", Message: "document target session or project changed; resend the document"},
			wantErr:  "document follow-up failed",
		},
		{
			name: "no active session",
			response: &bridge.Event{
				Type:           "result",
				Content:        "no active session",
				FollowUpStatus: bridge.FollowUpStatusNoActiveSession,
			},
			wantErr: "document follow-up failed",
		},
		{
			name:    "transport failure",
			err:     errors.New("bridge process died"),
			wantErr: "document follow-up failed",
		},
		{
			name:     "no response",
			response: nil,
			wantErr:  "document follow-up failed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newEnqueueTestService(func(ctx context.Context, req bridge.Request) (*bridge.Event, error) {
				if req.TargetRequestID != "run-9" || req.Options.Cwd != "/project-a" {
					t.Fatalf("bridge request = %+v, want the targeted document delivery", req)
				}
				return tc.response, tc.err
			})

			err := s.concurrentEnqueueFollowUp(1, 0, 42, "document analysis", nil, 7, "/project-a", "run-9")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}

			fo := s.output.(*fakeOutput)
			fo.mu.Lock()
			texts := append([]string(nil), fo.sentTexts...)
			confirmed := fo.confirmCalled
			fo.mu.Unlock()
			if confirmed {
				t.Fatal("a failed document follow-up must not confirm the message")
			}
			for _, txt := range texts {
				if strings.Contains(txt, "Adicionado à fila") {
					t.Fatalf("a failed document follow-up must not claim the queue: %q", txt)
				}
			}
		})
	}
}

// TestResumeMissingMessage pins AUR-003's user-facing outcome: a turn whose
// explicit resume target is gone ends with the distinct cold-resume message
// offering /new, confirms the message was handled, and preserves the stored
// pointer (no silent adoption).
func TestResumeMissingMessage(t *testing.T) {
	s := &Service{
		bridge:   &bridge.Bridge{},
		output:   &fakeOutput{},
		sessions: session.NewStore(),
	}
	s.sessions.SetSession(9, 0, 90, "/tmp/gone-session.jsonl")
	s.testBridgeQuery = func(ctx context.Context, req bridge.Request) (<-chan bridge.Event, error) {
		ch := make(chan bridge.Event, 1)
		ch <- bridge.Event{
			Type:    "error",
			Code:    bridge.CodeSessionResumeMissing,
			Message: "session resume target is unavailable: /tmp/gone-session.jsonl",
		}
		close(ch)
		return ch, nil
	}

	req := bridge.Request{
		Command:   "query",
		Prompt:    "hi",
		RequestID: "req-resume-missing",
		Options: bridge.RequestOptions{
			ChatID:   9,
			ThreadID: 0,
			UserID:   90,
			Resume:   "/tmp/gone-session.jsonl",
		},
	}

	s.executeAsync(context.Background(), 9, 0, 55, req, "hi", 90, false, 20, 50, false, runOwnership{})

	fo := s.output.(*fakeOutput)
	fo.mu.Lock()
	texts := append([]string(nil), fo.sentTexts...)
	confirmed := fo.confirmCalled
	fo.mu.Unlock()

	var coldResume *string
	for i := range texts {
		if strings.Contains(texts[i], "/new") && strings.Contains(texts[i], "sessão") {
			coldResume = &texts[i]
		}
	}
	if coldResume == nil {
		t.Fatalf("sent texts = %q, want the distinct cold-resume message offering /new", texts)
	}
	if strings.Contains(*coldResume, "provider") || strings.Contains(*coldResume, "créditos") {
		t.Fatalf("cold-resume message = %q, must not look like a provider error", *coldResume)
	}
	if !confirmed {
		t.Fatal("the handled turn should confirm the message")
	}
	if got := s.sessions.GetSession(9, 0, 90); got != "/tmp/gone-session.jsonl" {
		t.Fatalf("stored session = %q, want the prior pointer preserved", got)
	}
}

// TestFallbackPreservesPrimarySession covers AUR-004 task 1.6: a provider
// fallback run must not overwrite the stored primary session pointer; the
// fallback session is not adopted; next message returns to primary. Session
// adoption suppression is carried by runOwnership.
func TestFallbackPreservesPrimarySession(t *testing.T) {
	const (
		chatID   = int64(1)
		userID   = int64(100)
		primary  = "/tmp/primary.jsonl"
		fallback = "/tmp/fallback.jsonl"
	)
	sessions := session.NewStore()
	sessions.SetSession(chatID, 0, userID, primary)
	s := &Service{
		output:       &fakeOutput{},
		sessions:     sessions,
		runLogStates: make(map[string]*runLogState),
	}

	ch := make(chan bridge.Event, 8)
	ch <- bridge.Event{Type: "system", SessionFile: fallback}
	ch <- bridge.Event{Type: "assistant", Text: "hi"}
	ch <- bridge.Event{Type: "result", Content: "hi", SessionFile: fallback}
	close(ch)

	ownership := runOwnership{suppressSessionAdoption: true}
	s.ProcessBridgeEvents(chatID, 0, 0, ch, &fakeProgress{}, "hello", nil, userID, false, nil, nil, nil, ownership)

	if got := sessions.GetSession(chatID, 0, userID); got != primary {
		t.Fatalf("stored session = %q, want preserved primary %q (fallback not adopted)", got, primary)
	}
}
