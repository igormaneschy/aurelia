package main

import (
	"bytes"
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/session"
)

func TestUsageMessageGuidanceByKind(t *testing.T) {
	cases := []struct {
		name, mode, kind   string
		cancelParent       bool
		wantNew, wantRetry bool
	}{
		{"missing coded error", "missing_code", "missing", false, true, false},
		{"missing empty content", "empty", "missing", false, true, false},
		{"protocol", "protocol", "protocol", false, false, false},
		{"transient canceled parent", "missing_code", "transient", true, false, true},
		{"I/O errno open failure", "errno_path", "protocol", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ctx, cleanup := testApp(t)
			defer cleanup()
			a.bridge = usageStatsStub(t, tc.mode)
			sessionFile := filepath.Join(t.TempDir(), "session.jsonl")
			a.sessions.SetSession(1, 0, 100, sessionFile)
			callCtx := ctx
			if tc.cancelParent {
				var cancel context.CancelFunc
				callCtx, cancel = context.WithCancel(ctx)
				cancel()
			}
			var logs bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(prev) })
			reply, _ := handleTUIUsage(callCtx, a, 1, 0, 100)
			assertUsageGuidance(t, reply, tc.wantNew, tc.wantRetry)
			if !strings.Contains(logs.String(), "kind="+tc.kind) {
				t.Fatalf("log = %q, want kind=%s", logs.String(), tc.kind)
			}
			if strings.Contains(logs.String(), filepath.Dir(sessionFile)) {
				t.Fatalf("log %q carries the session directory", logs.String())
			}
		})
	}
}

func TestStatsErrorDoesNotDeleteSession(t *testing.T) {
	for _, mode := range []string{"missing_code", "empty", "protocol", "exit_before_reply", "exit_mid_request"} {
		t.Run(mode, func(t *testing.T) {
			a, ctx, cleanup := testApp(t)
			defer cleanup()
			dir := t.TempDir()
			store, err := session.NewPersistentStore(filepath.Join(dir, "sessions.json"))
			if err != nil {
				t.Fatalf("NewPersistentStore: %v", err)
			}
			a.sessions = store
			a.bridge = usageStatsStub(t, mode)
			file := filepath.Join(dir, "session.jsonl")
			content := []byte("{\"type\":\"session\"}\n")
			if err := os.WriteFile(file, content, 0o600); err != nil {
				t.Fatal(err)
			}
			store.SetSession(1, 0, 100, file)
			handleTUIUsage(ctx, a, 1, 0, 100)
			payload := &ipc.ProjectStatePayload{}
			fillTUIProjectUsage(ctx, a, 1, 0, 100, payload)
			if got := store.GetSession(1, 0, 100); got != file {
				t.Fatalf("stored session pointer = %q, want %q", got, file)
			}
			got, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(got, content) {
				t.Fatalf("session file: err=%v content=%q, want unchanged", err, got)
			}
		})
	}
}

// usageStubReplies maps a stub mode to the reply the stub sends for one
// get-session-stats request. Each mode exercises one failure kind.
var usageStubReplies = map[string]string{
	"missing_code":      "console.log(JSON.stringify({event:'error',request_id:rid,code:'session_resume_missing',message:'session resume target is unavailable'}));",
	"empty":             "console.log(JSON.stringify({event:'result',request_id:rid,content:''}));",
	"protocol":          "console.log(JSON.stringify({event:'result',request_id:rid,content:'{not json'}));",
	"exit_mid_request":  "process.stdout.write(JSON.stringify({event:'assistant',request_id:rid}) + '\\n', () => process.exit(1));",
	"errno_path":        "console.log(JSON.stringify({event:'error',request_id:rid,message:`EIO: i/o error, open '${req.options.resume}'`}));",
	"exit_before_reply": "process.exit(1);",
}

// usageStatsStub starts a real bridge whose stub answers get-session-stats in
// the given mode. Nothing here reads a real session or the user's HOME.
func usageStatsStub(t *testing.T, mode string) *bridge.Bridge {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required by the bridge")
	}
	reply, ok := usageStubReplies[mode]
	if !ok {
		t.Fatalf("unknown stub mode %q", mode)
	}
	dir := t.TempDir()
	script := "import { createInterface } from 'node:readline';\n" +
		"const input = createInterface({ input: process.stdin });\n" +
		"input.on('close', () => process.exit(0));\n" +
		"for await (const line of input) {\n" +
		"  const req = JSON.parse(line); const rid = req.request_id;\n  " + reply + "\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "stub.mjs"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	b := bridge.New(dir, "stub.mjs")
	b.SetEnvAllowlist([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir})
	t.Cleanup(b.Stop)
	return b
}

// usageSessionFixture stores a real session pointer backed by a real file in a
// persistent store and returns the file content for later comparison.
func usageSessionFixture(t *testing.T, chatID int64, threadID int, userID int64) (*session.Store, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	store, err := session.NewPersistentStore(filepath.Join(dir, "sessions.json"))
	if err != nil {
		t.Fatalf("NewPersistentStore: %v", err)
	}
	file := filepath.Join(dir, "session.jsonl")
	content := []byte("{\"type\":\"session\"}\n")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	store.SetSession(chatID, threadID, userID, file)
	return store, file, content
}

// assertUsageGuidance checks the user-facing reply: /new only when the stored
// session cannot be resumed, retry only when the failure may pass, and no raw
// bridge text.
func assertUsageGuidance(t *testing.T, reply string, wantNew, wantRetry bool) {
	t.Helper()
	if got := strings.Contains(reply, "/new"); got != wantNew {
		t.Fatalf("reply %q: /new mention = %v, want %v", reply, got, wantNew)
	}
	if got := strings.Contains(reply, "Tente novamente"); got != wantRetry {
		t.Fatalf("reply %q: retry mention = %v, want %v", reply, got, wantRetry)
	}
	if strings.Contains(reply, "resume target") || strings.Contains(reply, "{not json") {
		t.Fatalf("reply %q leaks raw bridge text", reply)
	}
}
