package pipeline

import (
	"testing"
	"time"
)

type fakeFeedbackClock struct {
	now time.Time
}

func (c *fakeFeedbackClock) Now() time.Time { return c.now }

// TestProgressFeedback_SuppressesRepeatedState guards LT4 with an injected
// clock and no sleep: at most one progress message per interval, identical
// consecutive messages suppressed while the state does not change, and a
// changed state delivered once the interval allows.
func TestProgressFeedback_SuppressesRepeatedState(t *testing.T) {
	rec := &recordingProgress{}
	clock := &fakeFeedbackClock{now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	fb := newProgressFeedback(rec, 10*time.Second, clock.Now)

	if !fb.Report(ProgressStateWaiting, "Ainda estou processando (20s).") {
		t.Fatal("first progress message must be delivered")
	}
	for i := 0; i < 3; i++ {
		clock.now = clock.now.Add(10 * time.Second)
		if fb.Report(ProgressStateWaiting, "Ainda estou processando (20s).") {
			t.Fatalf("repeated identical state must be suppressed at interval %d", i+1)
		}
	}

	clock.now = clock.now.Add(10 * time.Second)
	if !fb.Report(ProgressStateWaiting, "Ainda estou processando (50s).") {
		t.Fatal("changed message after interval must be delivered")
	}
	clock.now = clock.now.Add(time.Second)
	if fb.Report(ProgressStateWorking, "contexto compactado") {
		t.Fatal("changed state within interval must be throttled")
	}
	clock.now = clock.now.Add(9 * time.Second)
	if !fb.Report(ProgressStateWorking, "contexto compactado") {
		t.Fatal("changed state after interval must be delivered")
	}

	if got := len(rec.recorded()); got != 3 {
		t.Fatalf("delivered messages = %d, want 3", got)
	}
	if got := rec.recorded()[2]; got != ProgressStateWorking {
		t.Fatalf("last delivered state = %s, want working", got)
	}

	// Reset clears dedup for a new cycle but must not bypass the interval
	// measured from the last delivered message.
	fb.Reset()
	clock.now = clock.now.Add(time.Second)
	if fb.Report(ProgressStateWaiting, "Ainda estou processando (20s).") {
		t.Fatal("Reset must not bypass the feedback interval")
	}
	clock.now = clock.now.Add(9 * time.Second)
	if !fb.Report(ProgressStateWaiting, "Ainda estou processando (20s).") {
		t.Fatal("same message after Reset and elapsed interval must be delivered")
	}
	// Dedup applies again after the fresh cycle's send.
	clock.now = clock.now.Add(10 * time.Second)
	if fb.Report(ProgressStateWaiting, "Ainda estou processando (20s).") {
		t.Fatal("repeat after reset must be suppressed again while state is unchanged")
	}
}

// TestProgressFeedback_ResetPreservesZeroClockSend proves the interval gate
// uses a sent flag independent of the last-send timestamp: a first send at the
// zero clock still blocks a post-Reset send until the interval elapses.
func TestProgressFeedback_ResetPreservesZeroClockSend(t *testing.T) {
	rec := &recordingProgress{}
	clock := &fakeFeedbackClock{} // zero time.Time
	fb := newProgressFeedback(rec, 10*time.Second, clock.Now)

	if !fb.Report(ProgressStateWaiting, "Ainda estou processando (15s).") {
		t.Fatal("first report at zero clock must be delivered")
	}
	fb.Reset()
	clock.now = clock.now.Add(5 * time.Second)
	if fb.Report(ProgressStateWaiting, "Ainda estou processando (15s).") {
		t.Fatal("Reset bypassed interval after a zero-clock send")
	}
	clock.now = clock.now.Add(5 * time.Second)
	if !fb.Report(ProgressStateWaiting, "Ainda estou processando (15s).") {
		t.Fatal("same message at interval after zero-clock send must be delivered")
	}
}
