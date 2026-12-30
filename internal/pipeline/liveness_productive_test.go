package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// TestLivenessTimeout_ManyProductiveToolEventsThenSilenceStillCancels guards
// LT1 task 1.4: more than 100 productive tool events keep the idle window
// reset with no escalation, and once the bridge goes silent the staged
// watchdog still cancels with the idle origin.
func TestLivenessTimeout_ManyProductiveToolEventsThenSilenceStillCancels(t *testing.T) {
	const productiveEvents = 120
	ch := make(chan bridge.Event, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &livenessRecorder{}
	canceled := make(chan struct{})
	policy := livenessPolicy{idle: 200 * time.Millisecond, urgentLead: 20 * time.Millisecond, cancelLead: 20 * time.Millisecond}
	out := livenessIdleTimeoutWrapper(ctx, ch, policy, func() { close(canceled) }, rec.addOrigin, livenessHooks{
		probe:  func(context.Context) error { return nil },
		warn:   func(severity string, _ time.Duration) { rec.addWarn(severity) },
		notify: func(severity string, _ time.Duration) { rec.addNotify(severity) },
	})
	go func() {
		for i := 0; i < productiveEvents; i++ {
			ch <- bridge.Event{Type: "tool_use", Name: "Read"}
		}
	}()
	for i := 0; i < productiveEvents; i++ {
		select {
		case <-out:
		case <-time.After(2 * time.Second):
			t.Fatalf("productive tool event %d was not forwarded", i)
		}
	}
	if origins, warns, _ := rec.snapshot(); len(origins) != 0 || len(warns) != 0 {
		t.Fatalf("productive tool events escalated: origins=%v warns=%v", origins, warns)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog never canceled after tool events went silent")
	}
	origins, _, _ := rec.snapshot()
	if len(origins) != 1 || origins[0] != timeoutOriginIdleBridge {
		t.Fatalf("origins = %v, want exactly [%s]", origins, timeoutOriginIdleBridge)
	}
}
