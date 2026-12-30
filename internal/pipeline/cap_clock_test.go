package pipeline

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/session"
)

// fakeRunClock is a controlled clock for the run cap. The cap timer fires only
// when the test advances time past its deadline, so no real time elapses.
type fakeRunClock struct {
	mu       sync.Mutex
	now      time.Duration
	cap      time.Duration
	capTimer *fakeCapTimer
	created  chan time.Duration
}

type fakeCapTimer struct {
	deadline time.Duration
	fire     chan time.Time
	fired    bool
}

// newTimer returns the fake cap timer. Any other duration (the warning timer)
// gets a channel that never fires, because this test asserts only the cap.
func (c *fakeRunClock) newTimer(d time.Duration) (<-chan time.Time, func() bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d != c.cap {
		return make(chan time.Time), func() bool { return true }
	}
	t := &fakeCapTimer{deadline: c.now + d, fire: make(chan time.Time, 1)}
	c.capTimer = t
	c.created <- d
	return t.fire, func() bool { return true }
}

// advance moves the clock forward and fires the cap timer once its deadline passes.
func (c *fakeRunClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now += d
	if t := c.capTimer; t != nil && !t.fired && c.now >= t.deadline {
		t.fired = true
		t.fire <- time.Time{}
	}
}

// The run cap fires exactly at the configured value through the real
// executeAsync path: not before it, at it, with the cap origin and the
// configured-limit message.
func TestSafetyCap_FiresAtConfiguredValueThroughExecution(t *testing.T) {
	const capMinutes = 17
	capDur := time.Duration(capMinutes) * time.Minute
	clock := &fakeRunClock{cap: capDur, created: make(chan time.Duration, 1)}
	fo := &fakeOutput{}

	s := &Service{
		bridge:       &bridge.Bridge{},
		output:       fo,
		sessions:     session.NewStore(),
		config:       safetyCapConfig(capMinutes),
		timerFactory: clock.newTimer,
	}

	canceled := make(chan struct{})
	s.testBridgeQuery = func(ctx context.Context, _ bridge.Request) (<-chan bridge.Event, error) {
		ch := make(chan bridge.Event)
		go func() {
			<-ctx.Done()
			close(canceled)
			close(ch)
		}()
		return ch, nil
	}

	req := bridge.Request{
		Command:   "query",
		Prompt:    "hi",
		RequestID: "req-safety-cap",
		Options:   bridge.RequestOptions{ChatID: 9, ThreadID: 0, UserID: 90},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.executeAsync(context.Background(), 9, 0, 55, req, "hi", 90, false, false, runOwnership{})
	}()

	select {
	case <-clock.created:
	case <-time.After(5 * time.Second):
		t.Fatal("run cap timer was not created at the configured value")
	}

	clock.advance(capDur - time.Second)
	select {
	case <-canceled:
		t.Fatal("run was canceled before the configured cap")
	case <-time.After(50 * time.Millisecond):
	}

	clock.advance(time.Second)
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("run was not canceled at the configured cap")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("executeAsync did not return after the cap")
	}

	// Attribution: timeoutUserMessage selects the configured-limit text only for
	// the max_execution_timeout origin, so this message proves the stop was
	// attributed to the cap rather than to idle or another timeout.
	fo.mu.Lock()
	message := fo.lastError
	fo.mu.Unlock()
	if !strings.Contains(message, "limite configurado: 17 min") {
		t.Fatalf("user message = %q, want the configured 17 min limit", message)
	}
}
