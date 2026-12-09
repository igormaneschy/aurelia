package bridge

import (
	"context"
	"testing"
	"time"
)

func TestEffectivePriority(t *testing.T) {
	if got := effectivePriority(Request{Command: "query"}); got != PriorityInteractive {
		t.Fatalf("default = %v, want interactive", got)
	}
	if got := effectivePriority(Request{
		Command: "query",
		Options: RequestOptions{Security: &SecurityContext{AgentName: "nudge"}},
	}); got != PriorityBackground {
		t.Fatalf("nudge = %v, want background", got)
	}
	if got := effectivePriority(Request{Command: "query", Priority: PriorityCron}); got != PriorityCron {
		t.Fatalf("explicit cron = %v", got)
	}
}

func TestRequestSlotTracker_ReservedLowerPrioritySlot(t *testing.T) {
	tracker := newRequestSlotTracker()
	ctx := context.Background()

	if err := tracker.acquire(ctx, PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	if err := tracker.acquire(ctx, PriorityCron); err != nil {
		t.Fatalf("cron should use the reserved slot while interactive is active: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := tracker.acquire(ctx, PriorityBackground); err != nil {
			t.Errorf("background acquire: %v", err)
		}
		tracker.release(PriorityBackground)
	}()

	select {
	case <-done:
		t.Fatal("a second lower-priority request should wait for the reserved slot")
	case <-time.After(50 * time.Millisecond):
	}

	tracker.release(PriorityCron)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("background did not acquire after the reserved slot was freed")
	}
	tracker.release(PriorityInteractive)
}

func TestRequestSlotTracker_BackgroundUsesReservedSlot(t *testing.T) {
	tracker := newRequestSlotTracker()
	ctx := context.Background()

	if err := tracker.acquire(ctx, PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	if err := tracker.acquire(ctx, PriorityBackground); err != nil {
		t.Fatalf("background should use the reserved slot: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := tracker.acquire(ctx, PriorityCron); err != nil {
			t.Errorf("cron acquire: %v", err)
		}
		tracker.release(PriorityCron)
	}()

	select {
	case <-done:
		t.Fatal("cron should wait while the reserved slot is occupied by background")
	case <-time.After(50 * time.Millisecond):
	}

	tracker.release(PriorityBackground)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cron did not acquire after background released the reserved slot")
	}
	tracker.release(PriorityInteractive)
}

func TestRequestSlotTracker_CronUsesReservedSlot(t *testing.T) {
	tracker := newRequestSlotTracker()
	ctx := context.Background()

	if err := tracker.acquire(ctx, PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	if err := tracker.acquire(ctx, PriorityCron); err != nil {
		t.Fatalf("cron should use the reserved slot while interactive is active: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := tracker.acquire(ctx, PriorityBackground); err != nil {
			t.Errorf("background acquire: %v", err)
		}
		tracker.release(PriorityBackground)
	}()

	select {
	case <-done:
		t.Fatal("background should wait while cron occupies the reserved slot")
	case <-time.After(50 * time.Millisecond):
	}

	tracker.release(PriorityCron)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("background did not acquire after cron released the reserved slot")
	}
	tracker.release(PriorityInteractive)
}

func TestRequestSlotTracker_BackgroundWaitsForCron(t *testing.T) {
	tracker := newRequestSlotTracker()
	ctx := context.Background()

	if err := tracker.acquire(ctx, PriorityCron); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = tracker.acquire(ctx, PriorityBackground)
		tracker.release(PriorityBackground)
	}()

	time.Sleep(30 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("background should wait while cron is active")
	default:
	}

	tracker.release(PriorityCron)

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("background did not acquire after cron released")
	}
}

func TestBridge_PriorityQueue_ReservedSlotLetsBackgroundRun(t *testing.T) {
	dir := t.TempDir()
	const slowJS = `
const readline = require('readline');
const rl = readline.createInterface({ input: process.stdin, terminal: false });
rl.on('line', (line) => {
    let req;
    try { req = JSON.parse(line); } catch(e) { return; }
    const rid = req.request_id || "";
    if (req.command !== "query") return;
    const parts = (req.prompt || "").split(":");
    const tag = parts[0] || "done";
    const delay = parseInt(parts[1] || "0", 10) || 0;
    setTimeout(() => {
        process.stdout.write(JSON.stringify({event:"result",request_id:rid,content:tag}) + "\n");
    }, delay);
});
`
	b := newMockBridge(t, dir, slowJS)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	interactiveDone := make(chan struct{})
	go func() {
		defer close(interactiveDone)
		ch, err := b.Execute(ctx, Request{Command: "query", Prompt: "interactive:150"})
		if err != nil {
			t.Errorf("interactive Execute: %v", err)
			return
		}
		for range ch {
		}
	}()

	time.Sleep(20 * time.Millisecond)

	ev, err := b.ExecuteSync(ctx, Request{
		Command:  "query",
		Prompt:   "background:10",
		Priority: PriorityBackground,
	})
	if err != nil {
		t.Fatalf("background ExecuteSync: %v", err)
	}
	if ev.Content != "background" {
		t.Fatalf("content = %q, want background", ev.Content)
	}
	// If the background waited for the 150ms interactive query, its completion
	// would find interactiveDone closed. Checking the channel is deterministic
	// and avoids a brittle wall-clock threshold.
	select {
	case <-interactiveDone:
		t.Fatal("background completed after interactive; reserved slot did not apply")
	default:
	}

	<-interactiveDone
}

func TestRequestSlotTracker_AcquireRespectsContextCancel(t *testing.T) {
	tracker := newRequestSlotTracker()
	if err := tracker.acquire(context.Background(), PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	if err := tracker.acquire(context.Background(), PriorityCron); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := tracker.acquire(ctx, PriorityBackground); err == nil {
		t.Fatal("expected context error while waiting for slot")
		tracker.release(PriorityBackground)
	}
	tracker.release(PriorityCron)
	tracker.release(PriorityInteractive)
}
