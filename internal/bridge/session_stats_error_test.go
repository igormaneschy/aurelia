package bridge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSessionStatsErrorKeepsCause(t *testing.T) {
	err := statsError(SessionStatsTransient, context.DeadlineExceeded)
	var se *SessionStatsError
	if !errors.As(err, &se) || se.Kind != SessionStatsTransient {
		t.Fatalf("errors.As kind = %v, want transient SessionStatsError", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("errors.Is(err, DeadlineExceeded) = false for %v", err)
	}
}

func TestGetSessionStatsOnce_CanceledContextIsTransient(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var b Bridge
	_, err := b.getSessionStatsOnce(ctx, RequestOptions{})
	if got := SessionStatsKindOf(err); got != SessionStatsTransient {
		t.Fatalf("kind = %s, want transient for a canceled context: %v", got, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, Canceled) = false for %v", err)
	}
}

func TestStatsTransportKind(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want SessionStatsKind
	}{
		{"deadline", context.DeadlineExceeded, SessionStatsTransient},
		{"canceled", context.Canceled, SessionStatsTransient},
		{"too many streams", fmt.Errorf("bridge: wrapped: %w", errTooManyStreams), SessionStatsTransient},
		{"process exited", errProcessExitedWithoutEvents, SessionStatsTransient},
		{"local marshal failure", errors.New("bridge: marshal request: boom"), SessionStatsProtocol},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statsTransportKind(tc.err); got != tc.want {
				t.Fatalf("statsTransportKind(%v) = %s, want %s", tc.err, got, tc.want)
			}
		})
	}
}

func TestRetrySessionStats_RetriesTransientTwice(t *testing.T) {
	calls := 0
	_, err := retrySessionStats(context.Background(), func(context.Context) (*SessionStats, error) {
		calls++
		return nil, statsError(SessionStatsTransient, errTooManyStreams)
	})
	if calls != 1+sessionStatsMaxRetries {
		t.Fatalf("attempts = %d, want %d", calls, 1+sessionStatsMaxRetries)
	}
	if got := SessionStatsKindOf(err); got != SessionStatsTransient {
		t.Fatalf("kind = %s, want transient after exhausting retries", got)
	}
}

func TestRetrySessionStats_NonTransientIsNotRetried(t *testing.T) {
	for _, kind := range []SessionStatsKind{SessionStatsMissing, SessionStatsUnsupported, SessionStatsProtocol} {
		t.Run(string(kind), func(t *testing.T) {
			calls := 0
			_, err := retrySessionStats(context.Background(), func(context.Context) (*SessionStats, error) {
				calls++
				return nil, statsError(kind, errors.New("cause"))
			})
			if calls != 1 {
				t.Fatalf("attempts = %d, want 1 for kind %s", calls, kind)
			}
			if got := SessionStatsKindOf(err); got != kind {
				t.Fatalf("kind = %s, want %s", got, kind)
			}
		})
	}
}

func TestRetrySessionStats_SucceedsAfterTransientFailure(t *testing.T) {
	calls := 0
	stats, err := retrySessionStats(context.Background(), func(context.Context) (*SessionStats, error) {
		calls++
		if calls < 3 {
			return nil, statsError(SessionStatsTransient, errTooManyStreams)
		}
		return &SessionStats{TotalMessages: 7}, nil
	})
	if err != nil || stats == nil || stats.TotalMessages != 7 {
		t.Fatalf("stats = %+v, err = %v; want the third attempt result", stats, err)
	}
	if calls != 3 {
		t.Fatalf("attempts = %d, want 3", calls)
	}
}

func TestRetrySessionStats_ExpiredContextIsNotRetried(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := retrySessionStats(ctx, func(context.Context) (*SessionStats, error) {
		calls++
		cancel()
		return nil, statsError(SessionStatsTransient, ctx.Err())
	})
	if calls != 1 {
		t.Fatalf("attempts = %d, want 1 once the context is done", calls)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, Canceled) = false for %v", err)
	}
}

func TestSessionStatsMessageByKind(t *testing.T) {
	cases := []struct {
		kind      SessionStatsKind
		wantNew   bool
		wantRetry bool
	}{
		{SessionStatsMissing, true, false},
		{SessionStatsTransient, false, true},
		{SessionStatsUnsupported, false, false},
		{SessionStatsProtocol, false, false},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			msg := SessionStatsMessage(statsError(tc.kind, errors.New("/Users/x/secret.jsonl raw bridge text")))
			if strings.Contains(msg, "/new") != tc.wantNew {
				t.Fatalf("message %q: /new mention = %v, want %v", msg, !tc.wantNew, tc.wantNew)
			}
			if strings.Contains(msg, "Tente novamente") != tc.wantRetry {
				t.Fatalf("message %q: retry mention mismatch, want %v", msg, tc.wantRetry)
			}
			if strings.Contains(msg, "secret") || strings.Contains(msg, "/Users") || strings.Contains(msg, "raw bridge") {
				t.Fatalf("message %q leaks the cause", msg)
			}
			if tc.kind == SessionStatsMissing && !strings.Contains(msg, "não é apagado") {
				t.Fatalf("missing message %q must state that history is kept", msg)
			}
		})
	}
}

func TestBridge_GetSessionStats_ResumeMissingCodeIsMissing(t *testing.T) {
	dir := t.TempDir()
	missingMock := `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });

rl.on('line', (line) => {
    const req = JSON.parse(line);
    const rid = req.request_id || "";
    process.stdout.write(JSON.stringify({event:"error",request_id:rid,code:"session_resume_missing",message:"session resume target is unavailable"}) + "\n");
});

rl.on('close', () => process.exit(0));
`
	b := newMockBridge(t, dir, missingMock)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := b.GetSessionStats(ctx, RequestOptions{Resume: "/tmp/gone.jsonl"})
	if got := SessionStatsKindOf(err); got != SessionStatsMissing {
		t.Fatalf("kind = %s, want missing for the structured code: %v", got, err)
	}
}

const statsExitMidRequestJS = `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
rl.on('line', (line) => {
    const rid = JSON.parse(line).request_id || "";
    process.stdout.write(JSON.stringify({event:"assistant",request_id:rid}) + "\n", () => process.exit(1));
});
`

const statsExitBeforeEventJS = `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
rl.on('line', () => process.exit(1));
`

// A bridge that dies after a non-terminal event must not look like a protocol
// violation: the stream closed without a terminal event, a transport failure.
func TestBridge_GetSessionStats_ProcessExitMidRequestIsTransient(t *testing.T) {
	b := newMockBridge(t, t.TempDir(), statsExitMidRequestJS)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := b.GetSessionStats(ctx, RequestOptions{Resume: "/tmp/gone.jsonl"})
	if got := SessionStatsKindOf(err); got != SessionStatsTransient {
		t.Fatalf("kind = %s, want transient: %v", got, err)
	}
	if !errors.Is(err, errStreamClosedBeforeTerminal) {
		t.Fatalf("errors.Is(err, errStreamClosedBeforeTerminal) = false for %v", err)
	}
}

func TestBridge_GetSessionStats_ProcessExitBeforeEventIsTransient(t *testing.T) {
	b := newMockBridge(t, t.TempDir(), statsExitBeforeEventJS)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := b.GetSessionStats(ctx, RequestOptions{Resume: "/tmp/gone.jsonl"})
	if got := SessionStatsKindOf(err); got != SessionStatsTransient {
		t.Fatalf("kind = %s, want transient: %v", got, err)
	}
	if !errors.Is(err, errProcessExitedWithoutEvents) {
		t.Fatalf("errors.Is(err, errProcessExitedWithoutEvents) = false for %v", err)
	}
}
