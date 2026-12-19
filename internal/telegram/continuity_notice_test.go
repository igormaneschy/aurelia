package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
			turn := bc.rememberContinuityBeforeTurn(77, 3, 123, true)
			sessions.SetSession(77, 3, 123, writeTelegramContinuitySession(t, project, ""))

			bc.onTelegramTurnComplete(77, 3, 123, true, turn)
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
	turn := bc.rememberContinuityBeforeTurn(78, 0, 123, true)
	sessions.SetSession(78, 0, 123, writeTelegramContinuitySession(t, project, ""))

	start := time.Now()
	bc.onTelegramTurnComplete(78, 0, 123, true, turn)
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
	turn := bc.rememberContinuityBeforeTurn(79, 0, 123, true)
	sessions.SetSession(79, 0, 123, writeTelegramContinuitySession(t, project, ""))

	bc.onTelegramTurnComplete(79, 0, 123, true, turn)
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
		turn := bc.rememberContinuityBeforeTurn(80, 0, 123, true)
		sessions.SetSession(80, 0, 123, writeTelegramContinuitySession(t, project, ""))

		bc.onTelegramTurnComplete(80, 0, 123, true, turn)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
	})

	t.Run("unknown", func(t *testing.T) {
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true, PendingHandoffs: 2}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 81, 0)
		turn := bc.rememberContinuityBeforeTurn(81, 0, 123, true)
		sessions.SetSession(81, 0, 123, writeTelegramContinuitySession(t, project, ""))

		bc.onTelegramTurnComplete(81, 0, 123, true, turn)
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
		turn := bc.rememberContinuityBeforeTurn(82, 0, 123, true)
		sessions.SetSession(82, 0, 123, writeTelegramContinuitySession(t, project, "open-code"))

		bc.onTelegramTurnComplete(82, 0, 123, true, turn)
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
	turn := bc.rememberContinuityBeforeTurn(83, 0, 123, true)
	sessions.SetSession(83, 0, 123, writeTelegramContinuitySession(t, project, "pi"))

	bc.onTelegramTurnComplete(83, 0, 123, true, turn)
	bc.onTelegramTurnComplete(83, 0, 123, true, turn)
	call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(call.payload, "Retomada confirmada") {
		t.Fatalf("notice = %q, want confirmation", call.payload)
	}
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)

	turn = bc.rememberContinuityBeforeTurn(83, 0, 123, true)
	bc.onTelegramTurnComplete(83, 0, 123, true, turn)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)
}

func TestContinuityNoticeDoesNotNotifyHistoricalCrossScopeOrUnlinked(t *testing.T) {
	t.Run("historical", func(t *testing.T) {
		project := writeTelegramContinuityProject(t)
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 84, 0)
		sessions.SetSession(84, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
		turn := bc.rememberContinuityBeforeTurn(84, 0, 123, true)

		bc.onTelegramTurnComplete(84, 0, 123, true, turn)
		assertNoContinuityNotice(t, notices, 200*time.Millisecond)
	})

	t.Run("cross-project session", func(t *testing.T) {
		project := writeTelegramContinuityProject(t)
		otherProject := writeContinuityNoticeOtherProject(t)
		provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
		bc, sessions, _, notices := newContinuityNoticeController(t, provider, otherProject, 85, 0)
		sessions.SetSession(85, 0, 123, writeTelegramContinuitySession(t, project, "open-code"))
		turn := bc.rememberContinuityBeforeTurn(85, 0, 123, true)

		bc.onTelegramTurnComplete(85, 0, 123, true, turn)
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
		turn := bc.rememberContinuityBeforeTurn(86, 0, 123, true)

		bc.onTelegramTurnComplete(86, 0, 123, true, turn)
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
	turn := bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessions.SetSession(87, 0, 123, sessionA)
	bc.onTelegramTurnComplete(87, 0, 123, true, turn)
	first := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(first.payload, "personal/aurelia") {
		t.Fatalf("first notice = %q, want personal/aurelia", first.payload)
	}

	// Another thread and user must not inherit the first conversation's state.
	turn = bc.rememberContinuityBeforeTurn(87, 7, 123, true)
	sessions.SetSession(87, 7, 123, sessionA)
	bc.onTelegramTurnComplete(87, 7, 123, true, turn)
	thread := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if thread.threadID != 7 || !strings.Contains(thread.payload, "personal/aurelia") {
		t.Fatalf("thread notice = %+v, want thread 7 personal/aurelia", thread)
	}
	turn = bc.rememberContinuityBeforeTurn(87, 0, 999, true)
	sessions.SetSession(87, 0, 999, sessionA)
	bc.onTelegramTurnComplete(87, 0, 999, true, turn)
	user := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(user.payload, "personal/aurelia") {
		t.Fatalf("user notice = %q, want personal/aurelia", user.payload)
	}

	// Reset clears only the target conversation; the same session file can
	// notify again for that conversation, while other conversations remain deduped.
	bc.ResetSession(87, 0, 123, true, true)
	turn = bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessions.SetSession(87, 0, 123, sessionA)
	bc.onTelegramTurnComplete(87, 0, 123, true, turn)
	resetNotice := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	if !strings.Contains(resetNotice.payload, "Retomada confirmada") {
		t.Fatalf("notice after reset = %q, want confirmation", resetNotice.payload)
	}
	bc.onTelegramTurnComplete(87, 7, 123, true, turn)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)

	// Project change/reset clears the notice state and switches scope.
	bc.ResetSessionForProjectChange(87, 0, 123)
	sessions.SetCwd(87, 0, projectB)
	turn = bc.rememberContinuityBeforeTurn(87, 0, 123, true)
	sessionB := writeTelegramContinuitySession(t, projectB, "open-code")
	sessions.SetSession(87, 0, 123, sessionB)
	bc.onTelegramTurnComplete(87, 0, 123, true, turn)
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

func TestContinuityNoticeConcurrentTurnsKeepPerTurnBeforeSnapshot(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 91, 0)

	firstTurn := bc.rememberContinuityBeforeTurn(91, 0, 123, true)
	sessionFile := writeTelegramContinuitySession(t, project, "open-code")
	sessions.SetSession(91, 0, 123, sessionFile)
	secondTurn := bc.rememberContinuityBeforeTurn(91, 0, 123, true)
	if firstTurn == secondTurn || firstTurn == "" || secondTurn == "" {
		t.Fatalf("turn correlations = %q/%q, want distinct non-empty tokens", firstTurn, secondTurn)
	}

	// The later turn already saw the accepted handoff before it started: its
	// own snapshot suppresses the notice even though it completes first.
	bc.onTelegramTurnComplete(91, 0, 123, true, secondTurn)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)

	// The earlier turn captured no session/evidence before it started: its own
	// snapshot must still produce the confirmation notice out of order.
	bc.onTelegramTurnComplete(91, 0, 123, true, firstTurn)
	call := waitForContinuityNoticeWithin(t, notices, 2*time.Second)
	for _, want := range []string{"Retomada confirmada", "personal/aurelia", "open-code"} {
		if !strings.Contains(call.payload, want) {
			t.Fatalf("confirmed notice missing %q: %q", want, call.payload)
		}
	}

	bc.onTelegramTurnComplete(91, 0, 123, true, firstTurn)
	bc.onTelegramTurnComplete(91, 0, 123, true, secondTurn)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)
}

func TestContinuityNoticeResetDiscardsPendingTurnSnapshots(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	bc, sessions, _, notices := newContinuityNoticeController(t, provider, project, 92, 0)

	turn := bc.rememberContinuityBeforeTurn(92, 0, 123, true)
	sessions.SetSession(92, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc.ResetSession(92, 0, 123, true, false)
	bc.onTelegramTurnComplete(92, 0, 123, true, turn)
	assertNoContinuityNotice(t, notices, 200*time.Millisecond)
}

func TestContinuityNoticeUnfinishedTurnsDoNotAccumulateStoredSnapshots(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	bc, _, _, _ := newContinuityNoticeController(t, provider, project, 93, 0)
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		turn := bc.rememberContinuityBeforeTurn(93, 0, 123, true)
		if turn == "" || seen[turn] {
			t.Fatalf("turn %d correlation = %q, want distinct non-empty token", i, turn)
		}
		seen[turn] = true
	}
	if len(bc.continuityStates) != 1 {
		t.Fatalf("continuity states = %d, want one bounded per-conversation state", len(bc.continuityStates))
	}
}

func TestContinuityNoticeNilProviderLeavesNoStateOrToken(t *testing.T) {
	bc := &BotController{sessions: session.NewStore()}
	if turn := bc.rememberContinuityBeforeTurn(94, 0, 123, true); turn != "" {
		t.Fatalf("rememberContinuityBeforeTurn() = %q without provider, want empty", turn)
	}
	if len(bc.continuityStates) != 0 {
		t.Fatalf("continuity states = %d without provider, want 0", len(bc.continuityStates))
	}
}

func TestContinuityNoticePreTurnScanLogsOnlyAggregates(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	provider := &continuityNoticeTestProvider{status: memorycontext.Status{Available: true}}
	chatID := int64(9876543210)
	threadID := 4
	userID := int64(1234509876)
	bc, sessions, _, _ := newContinuityNoticeController(t, provider, project, chatID, threadID)
	sessionFile := writeTelegramContinuitySession(t, project, "pi")
	sessions.SetSession(chatID, threadID, userID, sessionFile)

	oldLogger := slog.Default()
	defer slog.SetDefault(oldLogger)
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))

	turn := bc.rememberContinuityBeforeTurn(chatID, threadID, userID, true)
	if turn == "" {
		t.Fatal("rememberContinuityBeforeTurn returned empty token")
	}
	output := strings.TrimSpace(buf.String())
	record := decodeSingleScanLogRecord(t, output)
	assertAllowedScanLogFields(t, record, output)
	assertScanLogAggregateValues(t, record)
	assertScanLogNoSensitiveData(t, output, sessionFile, project)
}

func decodeSingleScanLogRecord(t *testing.T, output string) map[string]any {
	t.Helper()
	lines := strings.Split(output, "\n")
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("scan log lines = %d, output %q, want exactly one aggregate line", len(lines), output)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatalf("decode scan log: %v: %q", err, lines[0])
	}
	return record
}

func assertAllowedScanLogFields(t *testing.T, record map[string]any, output string) {
	t.Helper()
	if strings.Count(output, "continuity pre-turn scan") != 1 {
		t.Fatalf("scan log emitted more than once: %q", output)
	}
	wantFields := map[string]bool{
		"time": true, "level": true, "msg": true,
		"duration_ms": true, "bytes_read": true, "entries_read": true,
		"truncated": true, "outcome": true, "errors": true,
	}
	for key := range record {
		if !wantFields[key] {
			t.Fatalf("scan log contains unexpected field %q: %q", key, output)
		}
	}
	for _, key := range []string{"duration_ms", "bytes_read", "entries_read", "truncated", "outcome", "errors"} {
		if _, ok := record[key]; !ok {
			t.Fatalf("scan log missing %q: %q", key, output)
		}
	}
}

func assertLogNumberAtLeast(t *testing.T, record map[string]any, key string, min float64) {
	t.Helper()
	value, ok := record[key].(float64)
	if !ok || value < min {
		t.Fatalf("%s = %v, want number >= %v", key, record[key], min)
	}
}

func assertScanLogAggregateValues(t *testing.T, record map[string]any) {
	t.Helper()
	if record["outcome"] != "confirmed" {
		t.Fatalf("outcome = %v, want confirmed", record["outcome"])
	}
	if truncated, ok := record["truncated"].(bool); !ok || truncated {
		t.Fatalf("truncated = %v, want false", record["truncated"])
	}
	assertLogNumberAtLeast(t, record, "duration_ms", 0)
	assertLogNumberAtLeast(t, record, "bytes_read", 1)
	assertLogNumberAtLeast(t, record, "entries_read", 1)
	if errorsCount, ok := record["errors"].(float64); !ok || errorsCount != 0 {
		t.Fatalf("errors = %v, want 0", record["errors"])
	}
}

func assertScanLogNoSensitiveData(t *testing.T, output, sessionFile, project string) {
	t.Helper()
	for _, forbidden := range []string{
		sessionFile, filepath.Dir(sessionFile), filepath.Base(sessionFile),
		project, "personal/aurelia", "private handoff body", "session-1",
		"9876543210", "1234509876",
	} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("scan log leaked %q: %q", forbidden, output)
		}
	}
}
