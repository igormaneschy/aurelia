// Package localrun owns the lifecycle of Desktop/TUI local pipeline runs.
//
// A Manager keeps runs independent from the IPC connection that started them,
// buffers their events for reattach, and enforces one active run per local
// session.
package localrun

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/pkg/idgen"
)

// State is the lifecycle state of a local run.
type State string

const (
	StateRunning   State = "running"
	StateCompleted State = "completed"
	StateCancelled State = "cancelled"
	StateFailed    State = "failed"
)

// Run is one local pipeline execution.
type Run struct {
	ID        string
	ChatID    int64
	ThreadID  int
	UserID    int64
	RequestID string

	mu              sync.Mutex
	state           State
	startedAt       time.Time
	completedAt     time.Time
	errMsg          string
	terminal        bool
	emitFiles       bool
	events          []ipc.IPCEvent
	limit           int
	seq             uint64
	notify          chan struct{}
	cancel          context.CancelFunc
	cancelRequested bool
	pipelineCancel  func()
	done            chan struct{}
	doneOnce        sync.Once
}

func newRun(id string, chatID int64, threadID int, userID int64, requestID string, limit int, now func() time.Time) *Run {
	if limit <= 0 {
		limit = 256
	}
	if id == "" {
		id = idgen.New()
	}
	return &Run{
		ID:        id,
		ChatID:    chatID,
		ThreadID:  threadID,
		UserID:    userID,
		RequestID: requestID,
		state:     StateRunning,
		startedAt: now(),
		limit:     limit,
		notify:    make(chan struct{}),
		done:      make(chan struct{}),
	}
}

// Done is closed when the run reaches a terminal state.
func (r *Run) Done() <-chan struct{} {
	return r.done
}

func (r *Run) setCancel(cancel context.CancelFunc) {
	r.mu.Lock()
	r.cancel = cancel
	requested := r.cancelRequested
	r.mu.Unlock()
	if requested {
		cancel()
	}
}

func (r *Run) setPipelineCancel(cancel func()) {
	r.mu.Lock()
	r.pipelineCancel = cancel
	r.mu.Unlock()
}

func (r *Run) requestCancel() {
	r.mu.Lock()
	if r.terminal {
		r.mu.Unlock()
		return
	}
	cancel := r.cancel
	if cancel == nil {
		r.cancelRequested = true
	}
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *Run) isTerminal() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.terminal
}

func (r *Run) completionTime() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.completedAt
}

// lastMessageBody returns the final assistant message text emitted by the run.
func (r *Run) lastMessageBody() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.events) - 1; i >= 0; i-- {
		if r.events[i].Type == ipc.EventTypeMessage && strings.TrimSpace(r.events[i].Body) != "" {
			return r.events[i].Body
		}
	}
	return ""
}

// State returns the current lifecycle state.
func (r *Run) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// IsTerminal reports whether the run reached a terminal state.
func (r *Run) IsTerminal() bool {
	return r.isTerminal()
}

// append stores an event with the next sequence number, dropping the oldest
// buffered event when the per-run limit is reached.
func (r *Run) append(event ipc.IPCEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	event.RunID = r.ID
	event.Seq = r.seq
	if r.limit > 0 && len(r.events) >= r.limit {
		r.events = r.events[1:]
	}
	r.events = append(r.events, event)
	r.broadcastLocked()
}

func (r *Run) broadcastLocked() {
	close(r.notify)
	r.notify = make(chan struct{})
}

func (r *Run) finish(state State, errMsg string, now time.Time) {
	r.mu.Lock()
	if r.terminal {
		r.mu.Unlock()
		return
	}
	r.state = state
	r.errMsg = errMsg
	r.completedAt = now
	r.terminal = true
	r.broadcastLocked()
	r.mu.Unlock()
	r.doneOnce.Do(func() { close(r.done) })
}

// snapshot returns the events after afterSeq, the oldest buffered sequence,
// the notification channel for the next append, and whether the run is
// terminal.
func (r *Run) snapshot(afterSeq uint64) (events []ipc.IPCEvent, firstSeq uint64, notify <-chan struct{}, terminal bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) > 0 {
		firstSeq = r.events[0].Seq
	}
	start := 0
	for start < len(r.events) && r.events[start].Seq <= afterSeq {
		start++
	}
	events = append([]ipc.IPCEvent(nil), r.events[start:]...)
	return events, firstSeq, r.notify, r.terminal
}

func (r *Run) info() ipc.RunInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	info := ipc.RunInfo{
		RunID:     r.ID,
		ChatID:    r.ChatID,
		State:     string(r.state),
		StartedAt: r.startedAt,
		LastSeq:   r.seq,
		Error:     r.errMsg,
	}
	if r.terminal {
		completed := r.completedAt
		info.CompletedAt = &completed
	}
	return info
}
