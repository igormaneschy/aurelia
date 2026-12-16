package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const crashImmediatelyMockJS = `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
rl.on('line', () => {
    process.exit(1);
});
rl.on('close', () => process.exit(0));
`

func newTestdataBridge(t *testing.T, name string) *Bridge {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read testdata %s: %v", name, err)
	}
	return newMockBridge(t, t.TempDir(), string(body))
}

func waitForPendingRequest(t *testing.T, b *Bridge) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.pendingMu.Lock()
		pending := len(b.pending)
		b.pendingMu.Unlock()
		if pending > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for a pending bridge request")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForDeathCount(t *testing.T, deaths *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := deaths.Load(); got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("onDeath count = %d, want %d", deaths.Load(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertBridgeAnswers(t *testing.T, b *Bridge) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("Ping() error: %v", err)
	}
	ch, err := b.Execute(ctx, Request{Command: "query", Prompt: "alive"})
	if err != nil {
		t.Fatalf("Execute(query) error: %v", err)
	}
	var gotResult bool
	for ev := range ch {
		if ev.Type == "result" {
			gotResult = true
			if ev.Content != "done" {
				t.Fatalf("result content = %q, want %q", ev.Content, "done")
			}
		}
	}
	if !gotResult {
		t.Fatal("query did not deliver a result event")
	}
}

func TestBridge_CompactSessionForcedCleanupAllowsRestart(t *testing.T) {
	b := newTestdataBridge(t, "compact_ignore_cancel.cjs")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type outcome struct {
		result *CompactSessionResult
		err    error
	}
	outcomeCh := make(chan outcome, 1)
	go func() {
		result, err := b.CompactSessionWithEvents(ctx, RequestOptions{}, nil)
		outcomeCh <- outcome{result: result, err: err}
	}()

	waitForPendingRequest(t, b)
	cancel()

	select {
	case got := <-outcomeCh:
		if got.result != nil {
			t.Fatalf("CompactSessionWithEvents() result = %+v, want nil", got.result)
		}
		if !errors.Is(got.err, context.Canceled) {
			t.Fatalf("CompactSessionWithEvents() error = %v, want context.Canceled", got.err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("CompactSessionWithEvents() did not return after forced cleanup")
	}

	assertBridgeAnswers(t, b)
}

func TestBridge_ForceCleanupConcurrentStopIsIdempotentAndRestartable(t *testing.T) {
	b := newTestdataBridge(t, "compact_ignore_cancel.cjs")

	var deaths atomic.Int32
	b.SetOnDeath(func() { deaths.Add(1) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("initial Ping() error: %v", err)
	}

	b.mu.Lock()
	child := b.cmd
	b.mu.Unlock()

	forceDone := make(chan struct{})
	go func() {
		b.forceTransportCleanup(child)
		close(forceDone)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		transitioning := b.stopping && b.started
		cleaned := !b.started
		b.mu.Unlock()
		if transitioning || cleaned {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("forced cleanup did not start")
		}
		time.Sleep(time.Millisecond)
	}

	stopDone := make(chan struct{})
	go func() {
		b.Stop()
		close(stopDone)
	}()

	for name, done := range map[string]<-chan struct{}{"force cleanup": forceDone, "Stop": stopDone} {
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatalf("%s deadlocked during concurrent retirement", name)
		}
	}

	if got := deaths.Load(); got != 0 {
		t.Fatalf("onDeath count after intentional cleanup/Stop = %d, want 0", got)
	}
	assertBridgeAnswers(t, b)
}

func TestBridge_StaleForceCleanupDoesNotRetireReplacement(t *testing.T) {
	b := newTestdataBridge(t, "compact_ignore_cancel.cjs")

	var deaths atomic.Int32
	b.SetOnDeath(func() { deaths.Add(1) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("initial Ping() error: %v", err)
	}
	b.mu.Lock()
	oldChild := b.cmd
	b.mu.Unlock()
	if oldChild == nil {
		t.Fatal("initial child is nil")
	}

	bridgeCtx, bridgeCancel := context.WithCancel(context.Background())
	defer bridgeCancel()
	compactCh, process, err := b.dispatchCompactSession(bridgeCtx, "compact-stale", RequestOptions{})
	if err != nil {
		t.Fatalf("dispatchCompactSession() error: %v", err)
	}
	if process != oldChild {
		t.Fatalf("compact dispatch bound child %p, want %p", process, oldChild)
	}

	b.Stop()
	for range compactCh {
	}
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("Ping() replacement error: %v", err)
	}
	b.mu.Lock()
	replacement := b.cmd
	b.mu.Unlock()
	if replacement == nil || replacement == oldChild {
		t.Fatalf("replacement child = %p, old = %p", replacement, oldChild)
	}

	b.forceTransportCleanup(oldChild)

	b.mu.Lock()
	afterChild := b.cmd
	afterStarted := b.started
	b.mu.Unlock()
	if !afterStarted || afterChild != replacement {
		t.Fatalf("stale cleanup altered replacement: started:%v child:%p replacement:%p", afterStarted, afterChild, replacement)
	}
	if got := deaths.Load(); got != 0 {
		t.Fatalf("onDeath count after stale cleanup = %d, want 0", got)
	}
	assertBridgeAnswers(t, b)
}

func TestBridge_OnDeathCalledOnceOnCrashAndNotOnCleanup(t *testing.T) {
	t.Run("crash notifies once", func(t *testing.T) {
		b := newMockBridge(t, t.TempDir(), crashImmediatelyMockJS)

		var deaths atomic.Int32
		b.SetOnDeath(func() { deaths.Add(1) })

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ch, err := b.Execute(ctx, Request{Command: "query", Prompt: "crash"})
		if err != nil {
			t.Fatalf("Execute() error: %v", err)
		}
		for range ch {
		}

		waitForDeathCount(t, &deaths, 1)
		time.Sleep(150 * time.Millisecond)
		if got := deaths.Load(); got != 1 {
			t.Fatalf("onDeath count = %d, want exactly 1 on unexpected crash", got)
		}
	})

	t.Run("cleanup and stop stay silent", func(t *testing.T) {
		b := newTestdataBridge(t, "compact_ignore_cancel.cjs")

		var deaths atomic.Int32
		b.SetOnDeath(func() { deaths.Add(1) })

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := b.Ping(ctx); err != nil {
			t.Fatalf("Ping() error: %v", err)
		}

		b.mu.Lock()
		child := b.cmd
		b.mu.Unlock()
		b.forceTransportCleanup(child)
		if got := deaths.Load(); got != 0 {
			t.Fatalf("onDeath count after forced cleanup = %d, want 0", got)
		}

		if err := b.Ping(ctx); err != nil {
			t.Fatalf("Ping() after forced cleanup error: %v", err)
		}
		b.Stop()
		if got := deaths.Load(); got != 0 {
			t.Fatalf("onDeath count after Stop = %d, want 0", got)
		}
	})
}

const slowQueryMockJS = `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
rl.on('line', (line) => {
    const req = JSON.parse(line);
    const rid = req.request_id || "";
    if (req.command === 'ping') {
        process.stdout.write(JSON.stringify({event:'pong',request_id:rid}) + '\n');
    } else if (req.command === 'query') {
        setTimeout(() => {
            process.stdout.write(JSON.stringify({event:'result',request_id:rid,content:'done'}) + '\n');
        }, 250);
    }
});
rl.on('close', () => process.exit(0));
`

func assertQueryDeliversResult(t *testing.T, ch <-chan Event, lostMsg string) {
	t.Helper()
	var gotResult bool
	for ev := range ch {
		if ev.Type == "result" {
			gotResult = true
			if ev.Content != "done" {
				t.Fatalf("result content = %q, want %q", ev.Content, "done")
			}
		}
	}
	if !gotResult {
		t.Fatal(lostMsg)
	}
}

func TestBridge_OldReaderCannotRetireReplacementAfterCleanup(t *testing.T) {
	b := newMockBridge(t, t.TempDir(), slowQueryMockJS)

	var deaths atomic.Int32
	b.SetOnDeath(func() { deaths.Add(1) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("initial Ping() error: %v", err)
	}
	b.mu.Lock()
	oldChild := b.cmd
	b.mu.Unlock()
	if oldChild == nil {
		t.Fatal("initial child is nil")
	}

	b.forceTransportCleanup(oldChild)
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("Ping() replacement after cleanup error: %v", err)
	}
	b.mu.Lock()
	replacement := b.cmd
	started := b.started
	b.mu.Unlock()
	if !started || replacement == nil || replacement == oldChild {
		t.Fatalf("replacement state = started:%v child:%p old:%p", started, replacement, oldChild)
	}

	ch, err := b.Execute(ctx, Request{Command: "query", Prompt: "alive", RequestID: "replacement-query"})
	if err != nil {
		t.Fatalf("Execute(query) on replacement error: %v", err)
	}

	b.finishReader(oldChild)

	b.mu.Lock()
	afterCmd := b.cmd
	afterStarted := b.started
	b.mu.Unlock()
	if !afterStarted || afterCmd != replacement {
		t.Fatalf("old reader altered replacement: started:%v child:%p replacement:%p", afterStarted, afterCmd, replacement)
	}
	if got := deaths.Load(); got != 0 {
		t.Fatalf("onDeath count after old reader exit = %d, want 0", got)
	}

	assertQueryDeliversResult(t, ch, "replacement query stream lost its result after old reader exited")
	assertBridgeAnswers(t, b)
}
