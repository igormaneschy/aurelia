package localrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

var (
	// ErrBusy means the session already has an active run.
	ErrBusy = errors.New("localrun: session already has an active run")
	// ErrNotFound means the requested run is not active or retained.
	ErrNotFound = errors.New("localrun: run not found")
	// ErrClosed means the manager is shutting down.
	ErrClosed = errors.New("localrun: manager closed")
)

// Options configures a Manager.
type Options struct {
	RunLog           runlog.Store
	BufferLimit      int
	RecentRetention  time.Duration
	MaxRecentPerChat int
}

// StartOptions describes one run to start.
type StartOptions struct {
	ChatID    int64
	ThreadID  int
	UserID    int64
	RequestID string
	// RunID optionally links the local run to the pipeline runlog id.
	RunID string
	// EmitFiles enables generated-file detection for explicit file requests.
	EmitFiles bool
	// Execute starts the pipeline and returns a function that cancels it.
	// It is called synchronously; the returned cancel function may be nil.
	Execute func(ctx context.Context, out *Output) (cancel func(), err error)
}

// Manager owns local runs independently from IPC connections.
type Manager struct {
	opts Options

	mu     sync.Mutex
	active map[int64]*Run
	recent map[int64][]*Run
	closed bool
	wg     sync.WaitGroup

	baseCtx context.Context
	cancel  context.CancelFunc
	now     func() time.Time
}

// NewManager creates a manager with bounded defaults.
func NewManager(opts Options) *Manager {
	if opts.BufferLimit <= 0 {
		opts.BufferLimit = 256
	}
	if opts.RecentRetention <= 0 {
		opts.RecentRetention = 15 * time.Minute
	}
	if opts.MaxRecentPerChat <= 0 {
		opts.MaxRecentPerChat = 20
	}
	baseCtx, cancel := context.WithCancel(context.Background())
	return &Manager{
		opts:    opts,
		active:  make(map[int64]*Run),
		recent:  make(map[int64][]*Run),
		baseCtx: baseCtx,
		cancel:  cancel,
		now:     time.Now,
	}
}

// Start reserves the session slot and starts the run in the background.
func (m *Manager) Start(opts StartOptions) (*Run, error) {
	if opts.Execute == nil {
		return nil, errors.New("localrun: execute function required")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrClosed
	}
	if _, exists := m.active[opts.ChatID]; exists {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	run := newRun(opts.RunID, opts.ChatID, opts.ThreadID, opts.UserID, opts.RequestID, m.opts.BufferLimit, m.now)
	run.emitFiles = opts.EmitFiles
	m.active[opts.ChatID] = run
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.execute(run, opts)
	}()
	return run, nil
}

func (m *Manager) execute(run *Run, opts StartOptions) {
	out := newOutput(run)
	ctx, cancel := context.WithCancel(m.baseCtx)
	run.setCancel(cancel)
	defer cancel()

	state := StateRunning
	defer func() {
		if r := recover(); r != nil {
			log.Printf("localrun: panic in run %s: %v", run.ID, r)
			out.Fail(fmt.Errorf("localrun panic: %v", r))
			state = StateFailed
		}
		m.finalize(run, state, out)
	}()

	pipelineCancel, err := opts.Execute(ctx, out)
	if err != nil {
		out.Fail(err)
	}
	if pipelineCancel != nil {
		run.setPipelineCancel(pipelineCancel)
	} else if err == nil {
		// No pipeline was started, so there is nothing left to wait for.
		out.ConfirmMessage(0, 0)
	}

	select {
	case <-out.Done():
	case <-ctx.Done():
		if pipelineCancel != nil {
			pipelineCancel()
		}
		out.Cancel()
	}

	switch {
	case ctx.Err() != nil:
		state = StateCancelled
	case out.Errored():
		state = StateFailed
	default:
		state = StateCompleted
	}
}

func (m *Manager) finalize(run *Run, state State, out *Output) {
	errText := ""
	if state == StateFailed {
		errText = out.ErrorText()
	}
	if run.emitFiles && m.opts.RunLog != nil {
		scanCtx, scanCancel := context.WithTimeout(context.Background(), 3*time.Second)
		record, scanErr := m.opts.RunLog.GetRun(scanCtx, run.ID)
		scanCancel()
		if scanErr == nil && record != nil && record.CWD != "" {
			files := scanGeneratedFiles(record.CWD, run.startedAt, run.ID)
			if len(files) == 0 {
				if text := run.lastMessageBody(); text != "" {
					files = mentionedGeneratedFiles(record.CWD, text, run.ID, m.now())
				}
			}
			for _, file := range files {
				body, marshalErr := json.Marshal(file)
				if marshalErr != nil {
					continue
				}
				run.append(ipc.IPCEvent{Type: ipc.EventTypeFile, Body: string(body)})
				eventCtx, eventCancel := context.WithTimeout(context.Background(), 2*time.Second)
				recordErr := m.opts.RunLog.RecordEvent(eventCtx, runlog.RunEvent{
					RunID:        run.ID,
					Timestamp:    m.now().Unix(),
					Phase:        observability.PhaseFileGenerated,
					Level:        "info",
					Message:      file.Name,
					MetadataJSON: string(body),
				})
				eventCancel()
				if recordErr != nil {
					log.Printf("localrun: persist generated file: %v", recordErr)
				}
			}
		}
	}

	completed := m.now()
	payload := ipc.RunStatePayload{
		RunID:       run.ID,
		ChatID:      run.ChatID,
		State:       string(state),
		StartedAt:   run.startedAt,
		CompletedAt: &completed,
		Error:       errText,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("localrun: run_state marshal error: %v", err)
	} else {
		run.append(ipc.IPCEvent{Type: ipc.EventTypeRunState, Body: string(body)})
	}
	run.append(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true})
	run.finish(state, errText, completed)
	m.complete(run)
}

func (m *Manager) complete(run *Run) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.active[run.ChatID]; current == run {
		delete(m.active, run.ChatID)
	}
	if m.closed {
		return
	}
	m.recent[run.ChatID] = append([]*Run{run}, m.recent[run.ChatID]...)
	if len(m.recent[run.ChatID]) > m.opts.MaxRecentPerChat {
		m.recent[run.ChatID] = m.recent[run.ChatID][:m.opts.MaxRecentPerChat]
	}
}

// Attach streams buffered and live events for a run. It returns when the run
// is terminal, the context is cancelled, or emit fails.
func (m *Manager) Attach(ctx context.Context, chatID int64, runID string, afterSeq uint64, emit func(ipc.IPCEvent) error) error {
	run := m.find(chatID, runID)
	if run == nil {
		return ErrNotFound
	}
	lastSeq := afterSeq
	for {
		events, firstSeq, notify, terminal := run.snapshot(lastSeq)
		if firstSeq > lastSeq+1 {
			body, _ := json.Marshal(ipc.RunGapPayload{Dropped: firstSeq - lastSeq - 1})
			if err := emit(ipc.IPCEvent{Type: ipc.EventTypeRunGap, Body: string(body), RunID: run.ID}); err != nil {
				return err
			}
		}
		for _, event := range events {
			if err := emit(event); err != nil {
				return err
			}
			lastSeq = event.Seq
		}
		if terminal {
			return nil
		}
		select {
		case <-notify:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Cancel cancels the active run for a session. An empty runID targets the
// session's active run.
func (m *Manager) Cancel(chatID int64, runID string) bool {
	m.mu.Lock()
	run := m.findLocked(chatID, runID)
	m.mu.Unlock()
	if run == nil || run.isTerminal() {
		return false
	}
	run.requestCancel()
	return true
}

// List returns the active run plus recent completed runs for a session.
func (m *Manager) List(ctx context.Context, chatID, userID int64, limit int) []ipc.RunInfo {
	if limit <= 0 {
		limit = 20
	}
	m.mu.Lock()
	m.pruneLocked()
	seen := make(map[string]bool)
	infos := make([]ipc.RunInfo, 0, limit)
	if run := m.active[chatID]; run != nil && (userID == 0 || run.UserID == userID) {
		info := run.info()
		seen[info.RunID] = true
		infos = append(infos, info)
	}
	for _, run := range m.recent[chatID] {
		if userID != 0 && run.UserID != userID {
			continue
		}
		info := run.info()
		if seen[info.RunID] {
			continue
		}
		seen[info.RunID] = true
		infos = append(infos, info)
	}
	m.mu.Unlock()

	if m.opts.RunLog != nil {
		records, err := m.opts.RunLog.ListRuns(ctx, chatID, limit)
		if err == nil {
			for _, record := range records {
				if record.Status == runlog.RunRunning || seen[record.RunID] {
					continue
				}
				if userID != 0 && record.UserID != 0 && record.UserID != userID {
					continue
				}
				seen[record.RunID] = true
				infos = append(infos, runInfoFromRecord(record))
			}
		}
	}

	sort.Slice(infos, func(i, j int) bool {
		return infos[i].StartedAt.After(infos[j].StartedAt)
	})
	if len(infos) > limit {
		infos = infos[:limit]
	}
	return infos
}

func runInfoFromRecord(record runlog.RunRecord) ipc.RunInfo {
	state := string(StateCompleted)
	switch record.Status {
	case runlog.RunFailed, runlog.RunTimedOut:
		state = string(StateFailed)
	case runlog.RunCanceled, runlog.RunInterrupted:
		state = string(StateCancelled)
	case runlog.RunRunning:
		state = string(StateRunning)
	}
	info := ipc.RunInfo{
		RunID:     record.RunID,
		ChatID:    record.ChatID,
		State:     state,
		StartedAt: record.StartedAt,
		Error:     record.Error,
	}
	if !record.CompletedAt.IsZero() {
		completed := record.CompletedAt
		info.CompletedAt = &completed
	}
	return info
}

func (m *Manager) find(chatID int64, runID string) *Run {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.findLocked(chatID, runID)
}

func (m *Manager) findLocked(chatID int64, runID string) *Run {
	if runID == "" {
		return m.active[chatID]
	}
	if run := m.active[chatID]; run != nil && run.ID == runID {
		return run
	}
	for _, run := range m.recent[chatID] {
		if run.ID == runID {
			return run
		}
	}
	return nil
}

func (m *Manager) pruneLocked() {
	cutoff := m.now().Add(-m.opts.RecentRetention)
	for chatID, runs := range m.recent {
		kept := runs[:0]
		for _, run := range runs {
			completed := run.completionTime()
			if completed.IsZero() || completed.After(cutoff) {
				kept = append(kept, run)
			}
		}
		if len(kept) == 0 {
			delete(m.recent, chatID)
			continue
		}
		m.recent[chatID] = kept
	}
}

// Close cancels every active run and waits for the workers until ctx expires.
func (m *Manager) Close(ctx context.Context) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	runs := make([]*Run, 0, len(m.active))
	for _, run := range m.active {
		runs = append(runs, run)
	}
	m.mu.Unlock()

	m.cancel()
	for _, run := range runs {
		run.requestCancel()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}
