package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/session"
)

type continuityFakeProvider struct {
	status memorycontext.Status
	err    error
}

func (f continuityFakeProvider) WorkingSet(context.Context, memorycontext.Scope) (memorycontext.WorkingSet, error) {
	return memorycontext.WorkingSet{}, nil
}

func (f continuityFakeProvider) Status(context.Context, memorycontext.Scope) (memorycontext.Status, error) {
	return f.status, f.err
}

func writeTelegramContinuityProject(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	marker := "workspace = \"personal\"\nproject = \"aurelia\"\n"
	if err := os.WriteFile(filepath.Join(project, ".ai-memory.toml"), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	return project
}

func writeTelegramContinuitySession(t *testing.T, cwd, origin string) string {
	t.Helper()
	sessionFile := filepath.Join(t.TempDir(), "session.jsonl")
	header := fmt.Sprintf("{\"type\":\"session\",\"version\":3,\"id\":\"s1\",\"cwd\":%q}\n", cwd)
	body := header
	userEntry, err := json.Marshal(map[string]any{
		"type": "message", "id": "u1", "parentId": nil,
		"message": map[string]any{"role": "user", "content": "start"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body += string(userEntry) + "\n"
	parentID := "u1"
	if origin != "" {
		entry := map[string]any{
			"type":       "custom_message",
			"id":         "h1",
			"parentId":   parentID,
			"timestamp":  "2026-12-15T12:00:00Z",
			"customType": "ai-memory-handoff",
			"content":    "> 📥 **ai-memory: pending handoff from previous session**\n> from \x60" + origin + "\x60 · created 2026-12-15T12:00:00Z\n\nprivate handoff body",
			"display":    false,
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		body += string(encoded) + "\n"
		parentID = "h1"
	}
	assistantEntry, err := json.Marshal(map[string]any{
		"type": "message", "id": "a1", "parentId": parentID,
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "ok"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body += string(assistantEntry) + "\n"
	if err := os.WriteFile(sessionFile, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return sessionFile
}

func TestCmdStatusShowsConfirmedContinuityAndOrigin(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, project)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
	}

	reply, err := bc.cmdStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdStatus error: %v", err)
	}
	for _, want := range []string{"Retomada confirmada", "personal/aurelia", "origem `pi`"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("status missing %q: %q", want, reply)
		}
	}
	if strings.Contains(reply, "private handoff body") {
		t.Fatalf("status copied handoff content: %q", reply)
	}
}

func TestCmdStatusPendingCountIsNotConfirmation(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, project)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, ""))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true, PendingHandoffs: 1}},
	}

	reply, err := bc.cmdStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdStatus error: %v", err)
	}
	if strings.Contains(reply, "Retomada confirmada") {
		t.Fatalf("pending count declared a resume: %q", reply)
	}
	for _, want := range []string{"sem confirmação", "handoffs pendentes: 1"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("status missing %q: %q", want, reply)
		}
	}
}

func TestCmdStatusUnavailableContinuesWithoutResume(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, project)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{err: errors.New("server down")},
	}

	reply, err := bc.cmdStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdStatus should not fail on memory outage: %v", err)
	}
	for _, want := range []string{"Contexto de memória indisponível", "sem retomada"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("status missing %q: %q", want, reply)
		}
	}
	if strings.Contains(reply, "Retomada confirmada") {
		t.Fatalf("outage declared a resume: %q", reply)
	}
}

func TestCmdStatusDifferentProjectDoesNotLeakContinuity(t *testing.T) {
	projectA := writeTelegramContinuityProject(t)
	projectB := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectB, ".ai-memory.toml"), []byte("workspace = \"personal\"\nproject = \"other\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, projectB)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, projectA, "open-code"))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
	}

	reply, err := bc.cmdStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdStatus error: %v", err)
	}
	if strings.Contains(reply, "Retomada confirmada") || strings.Contains(reply, "open-code") || strings.Contains(reply, "personal/aurelia") {
		t.Fatalf("different project leaked continuity: %q", reply)
	}
	if !strings.Contains(reply, "Sem contexto de retomada") {
		t.Fatalf("status should explain absence of context: %q", reply)
	}
}

func TestCmdStatusWithoutProjectDoesNotShowExternalContext(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	sessions := session.NewStore()
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true, PendingHandoffs: 3}},
	}

	reply, err := bc.cmdStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdStatus error: %v", err)
	}
	if strings.Contains(reply, "Retomada confirmada") || strings.Contains(reply, "origem") || strings.Contains(reply, "pi") {
		t.Fatalf("unlinked conversation showed external context: %q", reply)
	}
	if !strings.Contains(reply, "Sem projeto vinculado") {
		t.Fatalf("status should explain missing project link: %q", reply)
	}
}

func TestCmdMemoryStatusShowsContinuityAndDegrades(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, project)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true, Pages: 2}},
	}

	reply, err := bc.cmdMemoryStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("cmdMemoryStatus error: %v", err)
	}
	if !strings.Contains(reply, "Retomada confirmada") || !strings.Contains(reply, "origem `pi`") {
		t.Fatalf("memory status missing confirmation: %q", reply)
	}

	bc.memoryProvider = continuityFakeProvider{err: errors.New("server down")}
	reply, err = bc.cmdMemoryStatus(42, 0, 123, true)
	if err != nil {
		t.Fatalf("memory status outage should degrade: %v", err)
	}
	if !strings.Contains(reply, "Contexto de memória indisponível") || strings.Contains(reply, "Retomada confirmada") {
		t.Fatalf("degraded memory status = %q", reply)
	}
}

func waitForContinuityNotice(t *testing.T, ch <-chan deliveryCallRecord) deliveryCallRecord {
	t.Helper()
	select {
	case call := <-ch:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("automatic continuity notice was not sent")
		return deliveryCallRecord{}
	}
}

func TestTelegramFirstTurnContinuityNoticeBestEffortNoDuplicateOrLeak(t *testing.T) {
	project := writeTelegramContinuityProject(t)
	otherProject := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherProject, ".ai-memory.toml"), []byte("workspace = \"personal\"\nproject = \"other\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sender := &scriptedDeliverySender{}
	notices := make(chan deliveryCallRecord, 4)
	sender.setHandler(func(call deliveryCallRecord, _ int) error {
		if strings.Contains(call.payload, "Retomada confirmada") {
			notices <- call
		}
		return nil
	})
	sessions := session.NewStore()
	sessions.SetCwd(42, 0, project)
	bc := &BotController{
		sessions:       sessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
		deliverySender: sender,
	}

	turn := bc.rememberContinuityBeforeTurn(42, 0, 123, true)
	sessions.SetSession(42, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	bc.onTelegramTurnComplete(42, 0, 123, true, turn)
	call := waitForContinuityNotice(t, notices)
	for _, want := range []string{"Retomada confirmada", "personal/aurelia", "origem", "pi"} {
		if !strings.Contains(call.payload, want) {
			t.Fatalf("automatic notice missing %q: %q", want, call.payload)
		}
	}
	if strings.Contains(call.payload, "private handoff body") {
		t.Fatalf("automatic notice leaked handoff body: %q", call.payload)
	}

	sender.resetCalls()
	bc.onTelegramTurnComplete(42, 0, 123, true, turn)
	time.Sleep(50 * time.Millisecond)
	for _, duplicate := range sender.callRecords() {
		if strings.Contains(duplicate.payload, "Retomada confirmada") {
			t.Fatalf("duplicate automatic notice: %q", duplicate.payload)
		}
	}

	// Evidence already present before the turn is old history, not a new resume.
	oldSessions := session.NewStore()
	oldSessions.SetCwd(43, 0, project)
	oldSessions.SetSession(43, 0, 123, writeTelegramContinuitySession(t, project, "pi"))
	oldBC := &BotController{
		sessions:       oldSessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
		deliverySender: sender,
	}
	turn = oldBC.rememberContinuityBeforeTurn(43, 0, 123, true)
	sender.resetCalls()
	oldBC.onTelegramTurnComplete(43, 0, 123, true, turn)
	time.Sleep(50 * time.Millisecond)
	for _, call := range sender.callRecords() {
		if strings.Contains(call.payload, "Retomada confirmada") {
			t.Fatalf("old evidence notified as new resume: %q", call.payload)
		}
	}

	// A session file from another project must not notify this conversation.
	crossSessions := session.NewStore()
	crossSessions.SetCwd(44, 0, otherProject)
	crossSessions.SetSession(44, 0, 123, writeTelegramContinuitySession(t, project, "open-code"))
	crossBC := &BotController{
		sessions:       crossSessions,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
		deliverySender: sender,
	}
	turn = crossBC.rememberContinuityBeforeTurn(44, 0, 123, true)
	sender.resetCalls()
	crossBC.onTelegramTurnComplete(44, 0, 123, true, turn)
	time.Sleep(50 * time.Millisecond)
	for _, call := range sender.callRecords() {
		if strings.Contains(call.payload, "Retomada confirmada") || strings.Contains(call.payload, "open-code") {
			t.Fatalf("cross-project notice leaked: %q", call.payload)
		}
	}
}
