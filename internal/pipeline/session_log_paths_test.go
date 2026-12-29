package pipeline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/session"
)

// captureSessionLog returns what the standard logger wrote during fn.
func captureSessionLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	fn()
	return buf.String()
}

// requireBaseNameOnly asserts the log keeps base and none of the directory parts.
func requireBaseNameOnly(t *testing.T, out, base string, dirParts ...string) {
	t.Helper()
	if !strings.Contains(out, base) {
		t.Fatalf("log lost the base name %q: %q", base, out)
	}
	for _, part := range dirParts {
		if strings.Contains(out, part) {
			t.Fatalf("log kept directory fragment %q: %q", part, out)
		}
	}
}

// escalatingSessionStats returns context usage percentages one call at a time,
// repeating the last value once the list is exhausted.
func escalatingSessionStats(pcts []float64) func(context.Context, bridge.RequestOptions) (*bridge.SessionStats, error) {
	call := 0
	return func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		stats := &bridge.SessionStats{ContextUsagePct: pcts[call]}
		if call < len(pcts)-1 {
			call++
		}
		return stats, nil
	}
}

// TestRedactSessionErrorTextTable covers the helper's path rules one case each.
func TestRedactSessionErrorTextTable(t *testing.T) {
	cases := []struct {
		name, text, sessionPath string
		wantIn, wantOut         []string
	}{
		{"quoted path with spaces", "open '/Users/Igor Maneschy/.aurelia/x.jsonl' failed", "", []string{"'x.jsonl'"}, []string{"Maneschy", "Igor"}},
		{"several paths without a resume value", "a /Users/x/one.jsonl and /Users/y/two.jsonl", "", []string{"one.jsonl", "two.jsonl"}, []string{"/Users"}},
		{"relative path", "resume sessions/abc.jsonl gone", "sessions/abc.jsonl", []string{"abc.jsonl"}, []string{"sessions/"}},
		{"empty resume still reduces paths", "open /Users/x/a.jsonl", "", []string{"a.jsonl"}, []string{"/Users"}},
		{"bare session id is unchanged", "session 019dd-uuid not found", "019dd-uuid", []string{"session 019dd-uuid not found"}, nil},
		{"apostrophe in prose is not a quote", "can't open /a/b.jsonl", "", []string{"can't open b.jsonl"}, []string{"/a/"}},
		{"credential before a path", "api_key=ABCDEF/hunter2.jsonl", "", []string{"[CREDENTIAL_REDACTED]"}, []string{"ABCDEF", "hunter2"}},
		{"credential inside the resume path", "open /Users/x/token=abc/s.jsonl", "/Users/x/token=abc/s.jsonl", []string{"s.jsonl"}, []string{"/Users", "abc"}},
		{"credential glued to a quoted path", "key sk-abcdefghijklmnopqrstuvwx '/Users/a b/s.jsonl'", "", []string{"'s.jsonl'", "[API_KEY_REDACTED]"}, []string{"sk-abcdef", "a b", "/Users"}},
		{"mixed apostrophe in a double-quoted path with spaces", `open "/x/it's b/s.jsonl" failed`, "", []string{`"s.jsonl"`}, []string{"/x/", "it's b"}},
		{"apostrophe inside a double-quoted name", `open "/x/it's.jsonl" failed`, "", []string{`"it's.jsonl"`}, []string{"/x/"}},
		{"apostrophe in prose before a double-quoted path", `can't open "/a/b.jsonl" now`, "", []string{`can't open "b.jsonl" now`}, []string{"/a/"}}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := RedactSessionErrorText(errors.New(c.text), c.sessionPath)
			for _, want := range c.wantIn {
				if !strings.Contains(got, want) {
					t.Fatalf("got %q, want it to contain %q", got, want)
				}
			}
			for _, bad := range c.wantOut {
				if strings.Contains(got, bad) {
					t.Fatalf("got %q, must not contain %q", got, bad)
				}
			}
		})
	}
}

// TestCompactionFailureLogOmitsSessionPath covers session_lifecycle.go compaction failure.
func TestCompactionFailureLogOmitsSessionPath(t *testing.T) {
	const path = "/Users/Igor Maneschy/.aurelia/x.jsonl"
	s := newLifecycleTestService(t)
	s.tokenGuard = session.NewTokenGuard()
	s.config.SessionLifecycle = config.DefaultSessionLifecycleConfig()
	s.sessions.SetSession(1, 2, 100, path)
	s.testSessionStats = escalatingSessionStats([]float64{75, 80, 85})
	s.testCompactSession = func(_ context.Context, _ int64, _ int, _ int64, _ bridge.RequestOptions) (*bridge.CompactSessionResult, error) {
		return nil, fmt.Errorf("compaction open '%s': EIO", path)
	}
	req := &bridge.Request{Command: "query", Options: bridge.RequestOptions{Continue: true, Resume: path}}

	out := captureSessionLog(t, func() {
		for i := 0; i < 3; i++ {
			s.applyLifecycle(context.Background(), req, 1, 2, 100)
		}
	})

	if !strings.Contains(out, "compaction failed") {
		t.Fatalf("compaction failure was not logged: %q", out)
	}
	requireBaseNameOnly(t, out, "x.jsonl", "Maneschy", "Igor")
}

// TestRotationFailureLogOmitsSessionPath covers session_lifecycle.go rotation failure.
func TestRotationFailureLogOmitsSessionPath(t *testing.T) {
	const path = "/Users/Igor Maneschy/.aurelia/x.jsonl"
	s := newLifecycleTestService(t)
	s.tokenGuard = session.NewTokenGuard()
	s.config.SessionLifecycle = config.DefaultSessionLifecycleConfig()
	s.sessions.SetSession(1, 2, 100, path)
	s.testSessionStats = func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		return &bridge.SessionStats{ContextUsagePct: 96}, nil
	}
	s.testRotateSession = func(_ context.Context, _ int64, _ int, _ int64, _ bridge.RequestOptions) (*bridge.RotateSessionResult, error) {
		return nil, fmt.Errorf("rotate open '%s': EACCES", path)
	}
	req := &bridge.Request{Command: "query", Options: bridge.RequestOptions{Continue: true, Resume: path}}

	out := captureSessionLog(t, func() {
		s.applyLifecycle(context.Background(), req, 1, 2, 100)
	})

	if !strings.Contains(out, "rotation failed") {
		t.Fatalf("rotation failure was not logged: %q", out)
	}
	requireBaseNameOnly(t, out, "x.jsonl", "Maneschy", "Igor")
}

// TestRotatedFileMissingLogUsesBaseName covers the missing-new-file log (session_lifecycle.go:302).
func TestRotatedFileMissingLogUsesBaseName(t *testing.T) {
	const newPath = "/Users/Igor Maneschy/.aurelia/new.jsonl"
	s := newLifecycleTestService(t)
	s.tokenGuard = session.NewTokenGuard()
	s.config.SessionLifecycle = config.DefaultSessionLifecycleConfig()
	s.sessions.SetSession(1, 2, 100, "/tmp/old.jsonl")
	s.testSessionStats = func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		return &bridge.SessionStats{ContextUsagePct: 96}, nil
	}
	s.testRotateSession = func(_ context.Context, _ int64, _ int, _ int64, _ bridge.RequestOptions) (*bridge.RotateSessionResult, error) {
		return &bridge.RotateSessionResult{Success: true, OldSessionFile: "/tmp/old.jsonl", NewSessionFile: newPath}, nil
	}
	req := &bridge.Request{Command: "query", Options: bridge.RequestOptions{Continue: true, Resume: "/tmp/old.jsonl"}}

	out := captureSessionLog(t, func() {
		s.applyLifecycle(context.Background(), req, 1, 2, 100)
	})

	if !strings.Contains(out, "missing or empty") {
		t.Fatalf("missing rotated file was not logged: %q", out)
	}
	requireBaseNameOnly(t, out, "new.jsonl", "Maneschy", "Igor")
}

// TestResumeMissingLogOmitsSessionPath covers the process-death/resume branch
// in executeAsync (process_death_retry.go:186).
func TestResumeMissingLogOmitsSessionPath(t *testing.T) {
	const path = "/Users/igor/.aurelia/gone.jsonl"
	s := &Service{bridge: &bridge.Bridge{}, output: &fakeOutput{}, sessions: session.NewStore()}
	s.sessions.SetSession(9, 0, 90, path)
	s.testBridgeQuery = func(_ context.Context, _ bridge.Request) (<-chan bridge.Event, error) {
		ch := make(chan bridge.Event, 1)
		ch <- bridge.Event{Type: "error", Code: bridge.CodeSessionResumeMissing, Message: "session resume target is unavailable: " + path}
		close(ch)
		return ch, nil
	}
	req := bridge.Request{
		Command:   "query",
		Prompt:    "hi",
		RequestID: "req-log-path",
		Options:   bridge.RequestOptions{ChatID: 9, ThreadID: 0, UserID: 90, Resume: path},
	}

	out := captureSessionLog(t, func() {
		s.executeAsync(context.Background(), 9, 0, 55, req, "hi", 90, false, 20, 50, false, runOwnership{})
	})

	if !strings.Contains(out, "session resume missing") {
		t.Fatalf("resume-missing failure was not logged: %q", out)
	}
	requireBaseNameOnly(t, out, "gone.jsonl", "/Users", "igor")
}

// TestSessionLifecycleStatsLogOmitsSessionPath covers session_lifecycle.go:343.
// A stats failure can carry the path of a file other than the resume value.
func TestSessionLifecycleStatsLogOmitsSessionPath(t *testing.T) {
	const path = "/Users/alice/.aurelia/pi-agent/sessions/abc123.jsonl"
	const secret = "sk-abcdefghijklmnopqrstuvwx"
	tail := strings.Repeat("x", 3000)
	s, _, ownership := newLifecycleStatsService(t, func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		return nil, fmt.Errorf("open '%s' key=%s %s", path, secret, tail)
	})
	req := &bridge.Request{Options: bridge.RequestOptions{Continue: true, Resume: path}}

	line := captureSessionLog(t, func() {
		s.applyLifecycle(context.Background(), req, 1, 2, 100, ownership)
	})

	requireBaseNameOnly(t, line, "abc123.jsonl", "/Users/alice")
	if strings.Contains(line, secret) || !strings.Contains(line, "[API_KEY_REDACTED]") {
		t.Fatalf("synthetic secret not redacted: %q", line)
	}
	if strings.Contains(line, strings.Repeat("x", maxRunlogErrorRunes+1)) {
		t.Fatalf("log line not bounded to %d runes", maxRunlogErrorRunes)
	}
}
