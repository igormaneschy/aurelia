package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/session"
)

type continuityNoticeTestProvider struct {
	mu         sync.Mutex
	calls      int
	scopes     []memorycontext.Scope
	status     memorycontext.Status
	err        error
	panicValue any
	wait       chan struct{}
	ignoreCtx  bool
}

func (p *continuityNoticeTestProvider) WorkingSet(context.Context, memorycontext.Scope) (memorycontext.WorkingSet, error) {
	return memorycontext.WorkingSet{}, nil
}

func (p *continuityNoticeTestProvider) Status(ctx context.Context, scope memorycontext.Scope) (memorycontext.Status, error) {
	p.mu.Lock()
	p.calls++
	p.scopes = append(p.scopes, scope)
	panicValue := p.panicValue
	wait := p.wait
	ignoreCtx := p.ignoreCtx
	status := p.status
	err := p.err
	p.mu.Unlock()
	if panicValue != nil {
		panic(panicValue)
	}
	if wait != nil {
		if ignoreCtx {
			<-wait
		} else {
			select {
			case <-wait:
			case <-ctx.Done():
				return memorycontext.Status{}, ctx.Err()
			}
		}
	}
	return status, err
}

func (p *continuityNoticeTestProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *continuityNoticeTestProvider) recordedScopes() []memorycontext.Scope {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]memorycontext.Scope(nil), p.scopes...)
}

func writeContinuityNoticeOtherProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".ai-memory.toml"), []byte("workspace = \"personal\"\nproject = \"other\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newContinuityNoticeController(t *testing.T, provider memorycontext.Provider, project string, cwdChat int64, thread int) (*BotController, *session.Store, *scriptedDeliverySender, <-chan deliveryCallRecord) {
	t.Helper()
	sessions := session.NewStore()
	if project != "" {
		sessions.SetCwd(cwdChat, thread, project)
	}
	sender := &scriptedDeliverySender{}
	notices := make(chan deliveryCallRecord, 8)
	sender.setHandler(func(call deliveryCallRecord, _ int) error {
		notices <- call
		return nil
	})
	return &BotController{
		sessions:       sessions,
		memoryProvider: provider,
		deliverySender: sender,
	}, sessions, sender, notices
}

func waitForContinuityNoticeWithin(t *testing.T, ch <-chan deliveryCallRecord, timeout time.Duration) deliveryCallRecord {
	t.Helper()
	select {
	case call := <-ch:
		return call
	case <-time.After(timeout):
		t.Fatal("automatic continuity notice was not sent")
		return deliveryCallRecord{}
	}
}

func assertNoContinuityNotice(t *testing.T, ch <-chan deliveryCallRecord, wait time.Duration) {
	t.Helper()
	select {
	case call := <-ch:
		t.Fatalf("unexpected continuity notice: %+v", call)
	case <-time.After(wait):
	}
}

func TestContinuityNoticeFirstTurnOutageEvenWithoutEvidence(t *testing.T) {
	cases := []struct {
		name     string
		provider *continuityNoticeTestProvider
	}{
		{name: "error", provider: &continuityNoticeTestProvider{err: errors.New("server down")}},
		{name: "degraded", provider: &continuityNoticeTestProvider{status: memorycontext.Status{Available: true, Degraded: true}}},
		{name: "unavailable", provider: &continuityNoticeTestProvider{status: memorycontext.Status{Available: false}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project := writeTelegramContinuityProject(t)
			bc, sessions, _, notices := newContinuityNoticeController(t, tc.provider, project, 77, 3)
			bc.rememberContinuityBeforeTurn(77, 3, 123, true)
			sessions.SetSession(77, 3, 123, writeTelegramContinuitySession(t, project, ""))

			bc.onTelegramTurnComplete(77, 3, 123, true)
			call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
			for _, want := range []string{"Contexto de memória indisponível", "sem retomada", "personal/aurelia"} {
				if !strings.Contains(call.payload, want) {
					t.Fatalf("outage notice missing %q: %q", want, call.payload)
				}
			}
			if strings.Contains(call.payload, "Retomada confirmada") {
				t.Fatalf("outage notice declared a resume: %q", call.payload)
			}
			if call.threadID != 3 {
				t.Fatalf("notice thread = %d, want 3", call.threadID)
			}
			if tc.provider.callCount() != 1 {
				t.Fatalf("provider status calls = %d, want 1 even without evidence", tc.provider.callCount())
			}
		})
	}
}

func TestContinuityNoticeTimeoutWarnsWithoutBlockingReply(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	provider := &continuityNoticeTestProvider{wait: release, ignoreCtx: true}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 78, 0)
	bc.rememberContinuityBeforeTurn(78, 0, 123, true)
	sessions.SetSession(78, 0, 123, writeTelegramContinuitySession(t, project, ""))

	start := time.Now()
	bc.onTelegramTurnComplete(78, 0, 123, true)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("turn completion blocked for %v", elapsed)
	}
	call := waitForContinuityNoticeWithin(t, notices, 3*time.Second)
	unblock()
	if !strings.Contains(call.payload, "Contexto de memória indisponível") || !strings.Contains(call.payload, "sem retomada") {
		t.Fatalf("timeout notice = %q, want unavailable without resume", call.payload)
	}
	if strings.Contains(call.payload, "Retomada confirmada") {
		t.Fatalf("timeout declared a resume: %q", call.payload)
	}
}

func TestContinuityNoticeRecoversFromProviderPanic(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{panicValue: "boom"}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 79, 0)
	bc.rememberContinuityBeforeTurn(79, 0, 123, true)
	sessions.SetSession(79, 0, 123, writeTelegramContinuitySession(t, project, ""))

	bc.onTelegramTurnComplete(79, 0, 123, true)
	call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(call.payload, "Contexto de memória indisponível") || strings.Contains(call.payload, "Retomada confirmada") {
		t.Fatalf("panic notice = %q, want unavailable without resume", call.payload)
	}
}

func TestContinuityNoticeDistinguishesNoneUnknownAndConfirmed(t *testing.T) {
	project := writeTelegramContinuityProject(t)

	t.Run("none", func(t *testing.T) {
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 80, 0)
		bc.rememberContinuityBeforeTurn(80, 0, 123, true)
		sessions.SetSession(80, 0, 123, writeTelegramContinuitySession(t, project, ""))

		bc.onTelegramTurnComplete(80, 0, 123, true)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
	})

	t.Run("unknown", func(t *testing.T) {
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true, PendingHandoffs: 2}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 81, 0)
		bc.rememberContinuityBeforeTurn(81, 0, 123, true)
		sessions.SetSession(81, 0, 123, writeTelegramContinuitySession(t, project, ""))

		bc.onTelegramTurnComplete(81, 0, 123, true)
		call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
		for _, want := range []string{"Retomada sem confirmação", "handoffs pendentes: 2", "personal/aurelia"} {
			if !strings.Contains(call.payload, want) {
				t.Fatalf("unknown notice missing %q: %q", want, call.payload)
			}
		}
		if strings.Contains(call.payload, "Retomada confirmada") {
			t.Fatalf("pending count declared a resume: %q", call.payload)
		}
	})

	t.Run("confirmed", func(t *testing.T) {
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 82, 0)
		bc.rememberContinuityBeforeTurn(82, 0, 123, true)
		sessions.SetSession(82, 0, 123, writeTelegramContinuitySession(t, project, "open-code"))

		bc.onTelegramTurnComplete(82, 0, 123, true)
		call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
		for _, want := range []string{"Retomada confirmada", "personal/aurelia", "origem", "open-code"} {
			if !strings.Contains(call.payload, want) {
				t.Fatalf("confirmed notice missing %q: %q", want, call.payload)
			}
		}
		if strings.Contains(call.payload, "private handoff body") {
			t.Fatalf("confirmed notice copied handoff content: %q", call.payload)
		}
	})
}

func TestContinuityNoticeNoDuplicateAcrossTurnsOrConcurrentCallbacks(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 83, 0)
	bc.rememberContinuityBeforeTurn(83, 0, 123, true)
	sessions.SetSession(83, 0, 123, writeTelegramContinuitySession(t, project, "pi"))

	bc.onTelegramTurnComplete(83, 0, 123, true)
	bc.onTelegramTurnComplete(83, 0, 123, true)
	call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(call.payload, "Retomada confirmada") {
		t.Fatalf("notice = %q, want confirmation", call.payload)
	}
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)

	bc.rememberContinuityBeforeTurn(83, 0, 123, true)
	bc.onTelegramTurnComplete(83, 0, 123, true)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)
}

func TestContinuityNoticeDoesNotNotifyHistoricalCrossScopeOrUnlinked(t *testing.T) {
	t.Run("historical", func(t *testing.T) {
		project := writeTelegramContinuityProject(t)
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 84, 0)
		sessions.SetSession(84, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
		bc.rememberContinuityBeforeTurn(84, 0, 123, true)

		bc.onTelegramTurnComplete(84, 0, 123, true)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
	})

	t.Run("cross-project session", func(t *testing.T) {
		project := writeTelegramContinuityProject(t)
		otherProject := writeContinuityNoticeOtherProject(t)
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, otherProject, 85, 0)
		sessions.SetSession(85, 0, 123, writeTelegramContinuitySession(t, project, "open-code"))
		bc.rememberContinuityBeforeTurn(85, 0, 123, true)

		bc.onTelegramTurnComplete(85, 0, 123, true)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
		if scopes := provider.recordedScopes(); len(scopes) != 1 || scopes[0].ProjectRef() != "personal/other" {
			t.Fatalf("provider scopes = %+v, want only personal/other", scopes)
		}
	})

	t.Run("unlinked conversation", func(t *testing.T) {
		project := writeTelegramContinuityProject(t)
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, "", 86, 0)
		sessions.SetSession(86, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
		bc.rememberContinuityBeforeTurn(86, 0, 123, true)

		bc.onTelegramTurnComplete(86, 0, 123, true)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
		if provider.callCount() != 0 {
			t.Fatalf("provider status called %d times without a project binding", provider.callCount())
		}
	})
}

func TestContinuityNoticeStateIsPerConversationAndResetClearsIt(t *testing.T) {
	projectA := writeTelegramContinuityProject(t)
	projectB := writeContinuityNoticeOtherProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, projectA, 87, 0)
	sessions.SetCwd(87, 7, projectA)
	sessions.SetCwd(88, 0, projectA)

	sessionA := writeTelegramContinuitySession(t, projectA, "pi")
	bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessions.SetSession(87, 0, 123, sessionA)
	bc.onTelegramTurnComplete(87, 0, 123, true)
	first := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(first.payload, "personal/aurelia") {
		t.Fatalf("first notice = %q, want personal/aurelia", first.payload)
	}

	// Another thread and user must not inherit the first conversation's state.
	bc.rememberContinuityBeforeTurn(87, 7, 123, true)
	sessions.SetSession(87, 7, 123, sessionA)
	bc.onTelegramTurnComplete(87, 7, 123, true)
	thread := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if thread.threadID != 7 || !strings.Contains(thread.payload, "personal/aurelia") {
		t.Fatalf("thread notice = %+v, want thread 7 personal/aurelia", thread)
	}
	bc.rememberContinuityBeforeTurn(87, 0, 999, true)
	sessions.SetSession(87, 0, 999, sessionA)
	bc.onTelegramTurnComplete(87, 0, 999, true)
	user := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(user.payload, "personal/aurelia") {
		t.Fatalf("user notice = %q, want personal/aurelia", user.payload)
	}

	// Reset clears only the target conversation; the same session file can
	// notify again for that conversation, while other conversations remain deduped.
	bc.ResetSession(87, 0, 123, true, true)
	bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessions.SetSession(87, 0, 123, sessionA)
	bc.onTelegramTurnComplete(87, 0, 123, true)
	resetNotice := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(resetNotice.payload, "Retomada confirmada") {
		t.Fatalf("notice after reset = %q, want confirmation", resetNotice.payload)
	}
	bc.onTelegramTurnComplete(87, 7, 123, true)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)

	// Project change/reset clears the notice state and switches scope.
	bc.ResetSessionForProjectChange(87, 0, 123)
	sessions.SetCwd(87, 0, projectB)
	bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessionB := writeTelegramContinuitySession(t, projectB, "open-code")
	sessions.SetSession(87, 0, 123, sessionB)
	bc.onTelegramTurnComplete(87, 0, 123, true)
	projectNotice := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	for _, want := range []string{"Retomada confirmada", "personal/other", "origem", "open-code"} {
		if !strings.Contains(projectNotice.payload, want) {
			t.Fatalf("project notice missing %q: %q", want, projectNotice.payload)
		}
	}
	if strings.Contains(projectNotice.payload, "personal/aurelia") {
		t.Fatalf("project change leaked previous project: %q", projectNotice.payload)
	}
}
