package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/igormaneschy/aurelia/internal/commandresult"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
)

type continuityTUIProvider struct {
	status memorycontext.Status
	err    error
}

func (p continuityTUIProvider) WorkingSet(context.Context, memorycontext.Scope) (memorycontext.WorkingSet, error) {
	return memorycontext.WorkingSet{}, nil
}

func (p continuityTUIProvider) Status(context.Context, memorycontext.Scope) (memorycontext.Status, error) {
	return p.status, p.err
}

func writeTUIContinuitySession(t *testing.T, cwd, origin string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	header := fmt.Sprintf("{\"type\":\"session\",\"id\":\"s1\",\"cwd\":%q}\n", cwd)
	body := header +
		"{\"type\":\"message\",\"id\":\"u1\",\"parentId\":null,\"message\":{\"role\":\"user\"}}\n" +
		"{\"type\":\"custom_message\",\"id\":\"h1\",\"parentId\":\"u1\",\"customType\":\"ai-memory-handoff\",\"content\":\"> pending handoff from previous session\\n> from \x60" + origin + "\x60\\nprivate body\"}\n" +
		"{\"type\":\"message\",\"id\":\"a1\",\"parentId\":\"h1\",\"message\":{\"role\":\"assistant\"}}\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTUIProjectStateReportsConfirmedContinuity(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()
	project := tuiProjectMarkerDir(t, "personal", "aurelia")
	userID := tuiPersonaUserID(a)
	a.memoryProvider = continuityTUIProvider{status: memorycontext.Status{Available: true}}

	handler := makeTUIHandler(a)
	_ = handler(ctx, ipc.IPCMessage{Type: ipc.MsgTypeCommand, Text: "/cwd " + project}, (&testEmit{}).emit)
	a.sessions.SetSession(ipc.ReservedTUIChatID, 0, userID, writeTUIContinuitySession(t, project, "pi"))

	te := &testEmit{}
	if err := handler(ctx, ipc.IPCMessage{Type: ipc.MsgTypeProjectState, RequestID: "cont-1"}, te.emit); err != nil {
		t.Fatalf("project_state error: %v", err)
	}
	if te.count() != 3 || te.events[1].Type != ipc.EventTypeProjectState {
		t.Fatalf("events = %+v", te.events)
	}
	var payload ipc.ProjectStatePayload
	if err := json.Unmarshal([]byte(te.events[1].Body), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Continuity == nil {
		t.Fatal("expected continuity payload")
	}
	if payload.Continuity.State != string(memorycontext.ContinuityConfirmed) || payload.Continuity.Project != "personal/aurelia" || payload.Continuity.Origin != "pi" {
		t.Fatalf("continuity = %+v, want confirmed personal/aurelia origin pi", payload.Continuity)
	}
}

func TestTUIProjectStateReportsUnavailableContinuity(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()
	project := tuiProjectMarkerDir(t, "personal", "aurelia")
	a.memoryProvider = continuityTUIProvider{err: errors.New("memory down")}

	handler := makeTUIHandler(a)
	_ = handler(ctx, ipc.IPCMessage{Type: ipc.MsgTypeCommand, Text: "/cwd " + project}, (&testEmit{}).emit)
	te := &testEmit{}
	if err := handler(ctx, ipc.IPCMessage{Type: ipc.MsgTypeProjectState, RequestID: "cont-2"}, te.emit); err != nil {
		t.Fatalf("project_state error: %v", err)
	}
	var payload ipc.ProjectStatePayload
	if err := json.Unmarshal([]byte(te.events[1].Body), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Continuity == nil || payload.Continuity.State != string(memorycontext.ContinuityUnavailable) || payload.Continuity.Origin != "" {
		t.Fatalf("continuity = %+v, want unavailable without origin", payload.Continuity)
	}
}

func TestTUIResetAndNewReturnResetKind(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()
	handler := makeTUIHandler(a)
	for _, command := range []string{"/reset", "/new"} {
		te := &testEmit{}
		if err := handler(ctx, ipc.IPCMessage{
			Type: ipc.MsgTypeCommand, Text: command, Capabilities: []string{"structured_commands"}, RequestID: "reset-" + command,
		}, te.emit); err != nil {
			t.Fatalf("%s error: %v", command, err)
		}
		if len(te.events) < 2 || te.events[1].Type != ipc.EventTypeCommandResult {
			t.Fatalf("%s events = %+v, want command_result", command, te.events)
		}
		var result commandresult.Result
		if err := json.Unmarshal([]byte(te.events[1].Body), &result); err != nil {
			t.Fatalf("%s unmarshal: %v", command, err)
		}
		if result.Kind != "reset" {
			t.Fatalf("%s kind = %q, want reset", command, result.Kind)
		}
	}
}
