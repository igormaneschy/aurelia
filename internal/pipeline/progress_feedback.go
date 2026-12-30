package pipeline

import (
	"sync"
	"time"
)

// progressFeedback throttles long-run progress feedback before it reaches the
// surface: at most one message per interval, and no repetition of the same
// state/detail while the state has not changed.
type progressFeedback struct {
	mu         sync.Mutex
	reporter   ProgressReporter
	interval   time.Duration
	now        func() time.Time
	hasSent    bool
	lastAt     time.Time
	hasMessage bool
	lastState  ProgressState
	lastDetail string
}

func newProgressFeedback(reporter ProgressReporter, interval time.Duration, now func() time.Time) *progressFeedback {
	if now == nil {
		now = time.Now
	}
	return &progressFeedback{reporter: reporter, interval: interval, now: now}
}

// Report delivers state/detail to the reporter at most once per interval and
// suppresses consecutive identical state/detail. It reports whether the
// message was delivered.
func (f *progressFeedback) Report(state ProgressState, detail string) bool {
	if f == nil || f.reporter == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hasMessage && state == f.lastState && detail == f.lastDetail {
		return false
	}
	now := f.now()
	if f.hasSent && now.Sub(f.lastAt) < f.interval {
		return false
	}
	f.hasSent = true
	f.lastAt = now
	f.hasMessage = true
	f.lastState = state
	f.lastDetail = detail
	f.reporter.ReportState(state, detail)
	return true
}

// Reset starts a new feedback cycle after productive activity so the same
// message can be shown again when the state changes back. It clears only the
// identical-message suppression; the interval still counts from the last
// delivered message (including a zero-clock send).
func (f *progressFeedback) Reset() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.hasMessage = false
	f.mu.Unlock()
}
