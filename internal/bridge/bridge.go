package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	eventChannelBuffer       = 128
	maxNDJSONLineSize        = 10 * 1024 * 1024 // 10 MB safety limit per NDJSON line
	maxBridgeRequestBytes    = 256 * 1024
	stopReaderWait           = 10 * time.Second
	cleanupReaderWait        = 1 * time.Second
	processRetirementTimeout = 5 * time.Second

	// defaultExecuteTimeout bounds one Execute proxy when no pipeline cap is wired.
	defaultExecuteTimeout = 30 * time.Minute
)

var errTooManyStreams = errors.New("bridge: too many active request streams")

// errProcessExitedWithoutEvents is returned when a request stream closes with
// no event. Stats classify it as transient.
var errProcessExitedWithoutEvents = errors.New("bridge: process exited without producing any events")

// MaxBridgeRequestBytes is the maximum size of a serialized Request written
// to the bridge process stdin. The pipeline uses it as the budget when
// downsampling attached images to fit the transport.
const MaxBridgeRequestBytes = maxBridgeRequestBytes

// Bridge manages a long-lived TypeScript bridge process and communicates via
// stdin/stdout using NDJSON. Multiple requests are multiplexed over a single
// process using request_id correlation.
type Bridge struct {
	bridgeDir string // directory containing bridge/index.ts

	// softRulesEnforced is sent with every request; see SetSoftRulesEnforced.
	softRulesEnforced bool

	// command and args override the default "npx tsx index.ts" for testing.
	command string
	args    []string

	mu        sync.Mutex // guards process lifecycle
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeGate chan struct{} // serializes NDJSON writes without blocking Stop
	// childGeneration increments whenever a new child process starts. It is
	// part of cancellation flight identity so a replacement never inherits one.
	childGeneration uint64
	cancels         *cancelCoalescer

	// Detached IDs stay reserved until cancellation or a terminal event is
	// confirmed, so late events cannot be attributed to a different query.
	pending   map[string]*requestStream
	canceling map[string]*cancelReservation
	pendingMu sync.Mutex

	started  bool
	stopping bool

	// retiring marks the single owner currently retiring cmd; retireDone is
	// closed once that transition reaps the child and publishes clean state.
	retiring   bool
	retireDone chan struct{}

	// reqCounter generates unique request IDs.
	reqCounter atomic.Uint64

	// done is closed when the reader goroutine exits.
	done chan struct{}

	// onDeath is called when the process exits unexpectedly (not via Stop).
	onDeath func()

	// droppedEvents counts events dropped due to slow consumers.
	droppedEvents atomic.Uint64

	// envAllowlist restricts the child process environment. When nil, the bridge
	// inherits os.Environ() (insecure — leaks daemon secrets).
	envAllowlist []string

	slots        *requestSlotTracker
	streamBudget *aggregateStreamBudget
}

// New creates a Bridge that runs in bridgeDir.
// If bundlePath is non-empty, uses `node <filename>`. Otherwise falls back to `npx tsx index.ts`.
func New(bridgeDir string, bundlePath string) *Bridge {
	cmd := "npx"
	args := []string{"tsx", "index.ts"}
	if bundlePath != "" {
		cmd = "node"
		// Use just the filename since cmd.Dir is set to bridgeDir.
		// --experimental-strip-types allows TypeScript syntax in the bundle.
		args = []string{"--experimental-strip-types", filepath.Base(bundlePath)}
	}
	done := make(chan struct{})
	close(done) // closed = no process running, Stop() won't block
	return &Bridge{
		bridgeDir:    bridgeDir,
		command:      cmd,
		args:         args,
		pending:      make(map[string]*requestStream),
		done:         done,
		cancels:      newCancelCoalescer(),
		slots:        newRequestSlotTracker(),
		streamBudget: newAggregateStreamBudget(),
	}
}

// executeDeadlineFor returns the proxy deadline for one request. Pipeline runs set
// ExecuteDeadline; every other request keeps defaultExecuteTimeout.
func executeDeadlineFor(req Request) time.Duration {
	if req.ExecuteDeadline > 0 {
		return req.ExecuteDeadline
	}
	return defaultExecuteTimeout
}

// SetOnDeath registers a callback invoked when the bridge process exits
// unexpectedly. It is NOT called during intentional Stop().
func (b *Bridge) SetOnDeath(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onDeath = fn
}

// SetEnvAllowlist restricts the bridge process environment to the given
// "KEY=VALUE" pairs. When not set (or nil), the bridge inherits the full
// daemon environment. Call this once after New and before Start.
func (b *Bridge) SetEnvAllowlist(env []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.envAllowlist = env
}

// Start launches the bridge process. Safe to call multiple times — no-op if
// already running.
func (b *Bridge) Start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.startLocked()
}

func (b *Bridge) startLocked() error {
	if b.started {
		return nil
	}

	cmd := exec.Command(b.command, b.args...)
	cmd.Dir = b.bridgeDir
	if b.envAllowlist != nil {
		cmd.Env = b.envAllowlist
	}

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("bridge: stdin pipe: %w", err)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("bridge: stdout pipe: %w", err)
	}

	// Stderr goes to parent stderr for debugging.
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("bridge: start process: %w", err)
	}

	b.cmd = cmd
	b.stdin = stdinPipe
	b.started = true
	b.stopping = false
	b.childGeneration++
	b.done = make(chan struct{})

	go b.readLoop(cmd, stdoutPipe, b.done)

	return nil
}

// readLoop runs in a goroutine, reading stdout and routing events to pending
// request channels. When the process exits, all pending channels are closed.
func (b *Bridge) readLoop(child *exec.Cmd, stdout io.Reader, done chan struct{}) {
	defer close(done)
	defer func() {
		if r := recover(); r != nil {
			slog.Error("bridge: panic in readLoop", "error", r)
		}
		b.finishReader(child)
	}()

	// Use bufio.Scanner with maxNDJSONLineSize limit to prevent OOM from
	// oversized NDJSON lines. A token exceeding the limit produces ErrTooLong
	// without allocating the entire line.
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), maxNDJSONLineSize)

	for scanner.Scan() {
		buf := bytes.TrimRight(scanner.Bytes(), "\n\r")
		if len(buf) == 0 {
			continue
		}

		var ev Event
		if parseErr := json.Unmarshal(buf, &ev); parseErr != nil {
			log.Printf("bridge: failed to parse NDJSON line: %s", boundedEventText(parseErr.Error(), 512))
			continue
		}
		ev = normalizeEvent(ev)
		rid := ev.RequestID

		terminal := ev.IsTerminal()
		stream := b.streamForEvent(child, rid, terminal)
		if stream == nil {
			continue
		}
		if terminal {
			b.sendTerminalEvent(stream, ev, rid)
			stream.close()
		} else if !stream.deliver(ev) {
			b.droppedEvents.Add(1)
			slog.Warn("bridge: dropped event", "type", ev.Type, "rid", rid)
		}
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			slog.Error("bridge: NDJSON line exceeds max size", "max", maxNDJSONLineSize)
		} else if err != io.EOF {
			slog.Error("bridge: read error", "error", err)
		}
	}

}

func (b *Bridge) sendTerminalEvent(stream *requestStream, ev Event, rid string) {
	dropped, ok := stream.deliverTerminal(ev)
	if dropped > 0 {
		b.droppedEvents.Add(uint64(dropped))
		slog.Warn("bridge: dropped buffered events to deliver terminal", "count", dropped, "type", ev.Type, "rid", rid)
	}
	if !ok {
		b.droppedEvents.Add(1)
		slog.Error("bridge: terminal event could not be delivered", "type", ev.Type, "rid", rid)
	}
}

// Stop kills the bridge process. Safe to call multiple times.
func (b *Bridge) Stop() {
	b.retireCurrentChild(false, stopReaderWait)
}

// finishReader retires only its own current child. A child already claimed by
// Stop/forced cleanup, or replaced by a new process, is left to its owner.
func (b *Bridge) finishReader(child *exec.Cmd) {
	b.mu.Lock()
	if !b.started || b.cmd != child || b.retiring {
		b.mu.Unlock()
		return
	}
	stdin := b.stdin
	cb := b.onDeath
	retireDone := b.beginRetirementLocked()
	b.mu.Unlock()

	b.finishChildRetirement(processRetirement{
		child:      child,
		stdin:      stdin,
		retireDone: retireDone,
		onDeath:    cb,
	})
}

func waitBridgeProcess(child *exec.Cmd) {
	if child == nil {
		return
	}
	waitDone := make(chan struct{})
	go func() {
		defer close(waitDone)
		defer func() {
			if r := recover(); r != nil {
				slog.Error("bridge: panic in process wait", "error", r)
			}
		}()
		_ = child.Wait()
	}()
	select {
	case <-waitDone:
	case <-time.After(processRetirementTimeout):
		slog.Error("bridge: timeout waiting for process exit after kill")
	}
}

func notifyBridgeDeath(cb func()) {
	if cb == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("bridge: panic in onDeath callback", "error", r)
			}
		}()
		cb()
	}()
}

func waitReaderDone(done <-chan struct{}, timeout time.Duration) bool {
	if done == nil || timeout <= 0 {
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// DroppedEvents returns the number of events dropped due to slow consumers.
func (b *Bridge) DroppedEvents() uint64 {
	return b.droppedEvents.Load()
}

// Execute sends a request to the long-lived Bridge process and returns a
// channel of events for that request. The process stays alive after the
// request completes.
func (b *Bridge) Execute(ctx context.Context, req Request) (<-chan Event, error) {
	return b.execute(ctx, req, nil)
}

// ExecuteSync sends a request and blocks until a terminal event (result or error)
// is received. It returns that event. Intermediate events are discarded.
func (b *Bridge) ExecuteSync(ctx context.Context, req Request) (*Event, error) {
	return b.executeSync(ctx, req, nil)
}

func (b *Bridge) executeSync(ctx context.Context, req Request, process *exec.Cmd) (*Event, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ch, err := b.execute(ctx, req, process)
	if err != nil {
		return nil, err
	}

	var last *Event
	for ev := range ch {
		ev := ev
		last = &ev
		if ev.IsTerminal() {
			// Drain remaining events (shouldn't be any, but be safe).
			go func() {
				defer func() {
					if r := recover(); r != nil {
						slog.Error("bridge: panic in ExecuteSync drain", "error", r)
					}
				}()
				timer := time.NewTimer(30 * time.Second)
				defer timer.Stop()
				for {
					select {
					case _, ok := <-ch:
						if !ok {
							return
						}
					case <-timer.C:
						slog.Warn("bridge: ExecuteSync drain timed out after 30s",
							"request_id", req.RequestID)
						return
					}
				}
			}()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return last, nil
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if last != nil {
		return last, nil
	}
	return nil, errProcessExitedWithoutEvents
}

// A non-nil process restricts automatic cancellation to the original child.
func (b *Bridge) execute(ctx context.Context, req Request, process *exec.Cmd) (<-chan Event, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Assign/validate the transport identity and command schema before starting
	// the child or touching pending state. Invalid values must fail closed, not
	// become a shared empty routing key.
	if req.RequestID == "" {
		req.RequestID = fmt.Sprintf("req-%d", b.reqCounter.Add(1))
	} else if !validRequestID(req.RequestID) {
		return nil, fmt.Errorf("bridge: invalid request_id")
	}
	if req.TargetRequestID != "" && !validRequestID(req.TargetRequestID) {
		return nil, fmt.Errorf("bridge: invalid target_request_id")
	}
	if err := validateBridgeRequest(req); err != nil {
		return nil, err
	}
	req = withSoftRules(req, b.softRulesEnforced)
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("bridge: marshal request: %w", err)
	}
	if len(payload) > maxBridgeRequestBytes {
		return nil, fmt.Errorf("bridge: request exceeds maximum serialized size (%d bytes > %d limit)", len(payload), maxBridgeRequestBytes)
	}

	b.mu.Lock()
	if process != nil && (!b.started || b.stopping || b.cmd != process) {
		b.mu.Unlock()
		return nil, errCancelProcessGone
	}
	if !b.started {
		if err := b.startLocked(); err != nil {
			b.mu.Unlock()
			return nil, err
		}
	}
	child := b.cmd
	if b.streamBudget == nil {
		b.streamBudget = newAggregateStreamBudget()
	}
	streamBudget := b.streamBudget
	b.mu.Unlock()
	controlStream := req.Command == "cancel"
	probeStream := req.Command == "ping"
	var acquired bool
	switch {
	case controlStream:
		acquired = streamBudget.acquireControl()
	case probeStream:
		acquired = streamBudget.acquireProbe()
	default:
		acquired = streamBudget.acquire()
	}
	if !acquired {
		return nil, errTooManyStreams
	}
	stream := newRequestStream(eventChannelBuffer, streamBudget)
	switch {
	case controlStream:
		stream = newControlRequestStream(eventChannelBuffer, streamBudget)
	case probeStream:
		stream = newProbeRequestStream(eventChannelBuffer, streamBudget)
	}

	if err := b.registerPending(child, req, stream); err != nil {
		stream.close()
		return nil, err
	}

	priority := effectivePriority(req)
	trackPriority := b.slots != nil && !commandBypassesPriorityQueue(req.Command)
	if trackPriority {
		if err := b.slots.acquire(ctx, priority); err != nil {
			b.detachPending(req.RequestID, stream, false)
			return nil, err
		}
	}

	_, hasDeadline := ctx.Deadline()
	if err := b.writeRequest(ctx, child, controlStream && hasDeadline, payload); err != nil {
		if trackPriority {
			b.slots.release(priority)
		}
		b.detachPending(req.RequestID, stream, false)
		return nil, err
	}

	// Wrap channel with context cancellation.
	// The event payload is normalized to maxEventPayloadBytes, so this fixed
	// channel is a bounded (and explicit) additional byte budget for the
	// consumer-facing proxy: eventChannelBuffer * maxEventPayloadBytes.
	out := make(chan Event, eventChannelBuffer)
	executeTimeout := executeDeadlineFor(req)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("bridge: panic in Execute proxy", "error", r)
				b.detachPending(req.RequestID, stream, false)
			}
		}()
		var reservation *cancelReservation
		defer func() {
			// Close out and release the stream and priority slot before waiting
			// for an acknowledgement from the child.
			if reservation != nil {
				b.cancelDetachedQuery(child, req.RequestID, reservation)
			}
		}()
		defer func() {
			if trackPriority {
				b.slots.release(priority)
			}
		}()
		defer stream.discardQueued()
		defer close(out)

		cancelPending := func() {
			// Queries and stats get asynchronous cancellation. Manual compaction
			// has its own handshake; a cancel must not spawn another cancel.
			reservation = b.detachPending(req.RequestID, stream, commandReservesCancel(req.Command))
		}

		// Hard timeout to prevent goroutine leak if bridge process hangs
		// and never closes ch. Set from the pipeline cap plus a grace period.
		timer := time.NewTimer(executeTimeout)
		defer timer.Stop()

		forward := func(ev Event) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				cancelPending()
				return false
			case <-timer.C:
				slog.Error("bridge: Execute proxy goroutine timed out",
					"timeout", executeTimeout, "request_id", req.RequestID)
				cancelPending()
				return false
			}
		}

		drainOverflow := func() {
			for {
				if ov, has := stream.dequeueOverflow(); has {
					if !forward(ov) {
						return
					}
					continue
				}
				return
			}
		}

		for {
			// Prefer the fast channel so events keep FIFO order (overflow only
			// holds spillover after the channel buffer fills).
			select {
			case ev, ok := <-stream.ch:
				if !ok {
					drainOverflow()
					return
				}
				stream.consumeFast(ev)
				if !forward(ev) {
					return
				}
				continue
			default:
			}

			if ev, ok := stream.dequeueOverflow(); ok {
				if !forward(ev) {
					return
				}
				continue
			}

			select {
			case ev, ok := <-stream.ch:
				if !ok {
					drainOverflow()
					return
				}
				stream.consumeFast(ev)
				if !forward(ev) {
					return
				}
			case <-ctx.Done():
				cancelPending()
				return
			case <-timer.C:
				slog.Error("bridge: Execute proxy goroutine timed out",
					"timeout", executeTimeout, "request_id", req.RequestID)
				cancelPending()
				return
			}
		}
	}()

	return out, nil
}

// CancelRequest asks the bridge process to cancel an in-flight request.
func (b *Bridge) CancelRequest(ctx context.Context, requestID string) error {
	return b.cancelRequest(ctx, requestID, nil)
}

func (b *Bridge) cancelRequest(ctx context.Context, requestID string, process *exec.Cmd) error {
	if !validRequestID(requestID) {
		return fmt.Errorf("bridge: invalid cancellation request_id")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	child, generation, err := b.cancelChild(process)
	if err != nil {
		return cancelRequestError(requestID, err)
	}
	key := cancelFlightKey{generation: generation, target: requestID}
	coalescer := b.cancelCoalescer()
	if err := coalescer.do(ctx, key, func(flightCtx context.Context) error {
		return b.sendCancelRequest(flightCtx, child, requestID)
	}); err != nil {
		return cancelRequestError(requestID, err)
	}
	return nil
}

// pingBusyRetryInterval is the wait between attempts while the probe slot is busy.
const pingBusyRetryInterval = 10 * time.Millisecond

// pingDefaultBusyWait bounds Ping when the caller set no deadline. It equals the
// longest caller deadline in the daemon (the cron liveness probe, 30 s).
var pingDefaultBusyWait = 30 * time.Second

// Ping verifies the bridge process can start and respond to a ping command.
// The ping takes the single probe slot. While another probe holds it, Ping
// retries every pingBusyRetryInterval until the slot frees or ctx ends. Any
// other error returns at once. When ctx ends while the slot is busy, the error
// wraps both the context error and errTooManyStreams, so "busy" can be told
// apart from "not responding".
func (b *Bridge) Ping(ctx context.Context) error {
	return b.pingWith(ctx, b.ExecuteSync)
}

func pingReply(ev *Event) error {
	switch {
	case ev.Type == "error":
		return fmt.Errorf("bridge: ping returned error: %s", ev.Message)
	case ev.Type != "pong":
		return fmt.Errorf("bridge: ping expected pong, got %q", ev.Type)
	}
	return nil
}

// pingWith runs the ping loop with attempt as the single probe. Ping passes
// ExecuteSync; tests script the attempts through it.
func (b *Bridge) pingWith(ctx context.Context, attempt func(context.Context, Request) (*Event, error)) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, pingDefaultBusyWait)
		defer cancel()
	}
	retry := time.NewTimer(pingBusyRetryInterval)
	defer retry.Stop()
	var busy error
	for {
		ev, err := attempt(ctx, Request{Command: "ping"})
		if err == nil {
			return pingReply(ev)
		}
		if !errors.Is(err, errTooManyStreams) {
			if busy != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				return fmt.Errorf("bridge: ping failed: probe slot still busy: %w: %w", ctx.Err(), busy)
			}
			return fmt.Errorf("bridge: ping failed: %w", err)
		}
		busy = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("bridge: ping failed: probe slot still busy: %w: %w", ctx.Err(), err)
		case <-retry.C:
		}
		retry.Reset(pingBusyRetryInterval)
	}
}

// RotateSessionResult holds the result of a rotate-session command.
type RotateSessionResult struct {
	Success        bool   `json:"success"`
	OldSessionFile string `json:"old_session_file,omitempty"`
	OldSessionID   string `json:"old_session_id,omitempty"`
	NewSessionFile string `json:"new_session_file,omitempty"`
	NewSessionID   string `json:"new_session_id,omitempty"`
	SummaryLength  int    `json:"summary_length,omitempty"`
	TokensBefore   int    `json:"tokens_before,omitempty"`
}

// RotateSession rotates a session by compacting the old one and creating a new
// one seeded with the structured summary. Returns the new session file path.
func (b *Bridge) RotateSession(ctx context.Context, opts RequestOptions) (*RotateSessionResult, error) {
	ev, err := b.ExecuteSync(ctx, Request{
		Command: "rotate-session",
		Options: opts,
	})
	if err != nil {
		return nil, fmt.Errorf("bridge: rotate-session: %w", err)
	}
	if ev.Type == "error" {
		return nil, fmt.Errorf("bridge: rotate-session error: %s", ev.Message)
	}
	if ev.Content == "" {
		return nil, nil
	}
	var result RotateSessionResult
	if err := json.Unmarshal([]byte(ev.Content), &result); err != nil {
		return nil, fmt.Errorf("bridge: rotate-session parse: %w", err)
	}
	return &result, nil
}

// stripHeavyOptions returns a copy of opts without fields a lightweight
// metadata command never needs: inline images and the system prompt. Passing
// them through can push the serialized request over the bridge transport
// limit even though the command itself is tiny.
func stripHeavyOptions(opts RequestOptions) RequestOptions {
	opts.Images = nil
	opts.SystemPrompt = ""
	return opts
}

// GetSessionStats returns PI session statistics for the given session file.
// Failures are typed as *SessionStatsError; only transient ones are retried,
// within the caller's context.
func (b *Bridge) GetSessionStats(ctx context.Context, opts RequestOptions) (*SessionStats, error) {
	return retrySessionStats(ctx, func(attemptCtx context.Context) (*SessionStats, error) {
		return b.getSessionStatsOnce(attemptCtx, opts)
	})
}

// GetSessionHistory returns UI-safe user/assistant messages from a PI session.
// If opts.Resume is empty the bridge returns an empty history without creating
// a new session.
func (b *Bridge) GetSessionHistory(ctx context.Context, opts RequestOptions) ([]SessionHistoryMessage, error) {
	ev, err := b.ExecuteSync(ctx, Request{
		Command: "get-session-history",
		Options: stripHeavyOptions(opts),
	})
	if err != nil {
		return nil, fmt.Errorf("bridge: get-session-history: %w", err)
	}
	if ev.Type == "error" {
		return nil, fmt.Errorf("bridge: get-session-history error: %s", ev.Message)
	}
	if ev.Content == "" {
		return nil, nil
	}
	var messages []SessionHistoryMessage
	if err := json.Unmarshal([]byte(ev.Content), &messages); err != nil {
		// An oversized history truncated by the bridge sanitizer (or any
		// other malformed payload) must not surface as a fatal error: the
		// TUI treats history as best-effort. Log for diagnosis and degrade
		// to an empty history instead.
		slog.Warn("bridge: get-session-history parse error; returning empty history",
			"error", err, "content_bytes", len(ev.Content))
		return []SessionHistoryMessage{}, nil
	}
	return messages, nil
}

// ModelInfo describes a model available through the bridge.
type ModelInfo struct {
	Provider       string `json:"provider"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	SupportsImages bool   `json:"supportsImages"`
}

// ListModels returns all models with configured auth from the PI model registry.
// When refresh is true, the bridge reloads models.json and resets any cached
// provider state before returning the list.
func (b *Bridge) ListModels(ctx context.Context, refresh bool) ([]ModelInfo, error) {
	ev, err := b.ExecuteSync(ctx, Request{Command: "list-models", Refresh: refresh})
	if err != nil {
		return nil, fmt.Errorf("bridge: list-models failed: %w", err)
	}
	if ev.Type == "error" {
		return nil, fmt.Errorf("bridge: list-models error: %s", ev.Message)
	}
	if ev.Content == "" {
		return nil, nil
	}
	var models []ModelInfo
	if err := json.Unmarshal([]byte(ev.Content), &models); err != nil {
		// A truncated/malformed payload must not surface as a fatal error:
		// the TUI model picker treats the catalog as best-effort. Log for
		// diagnosis and degrade to an empty catalog instead.
		slog.Warn("bridge: list-models parse error; returning empty catalog",
			"error", err, "content_bytes", len(ev.Content))
		return []ModelInfo{}, nil
	}
	return models, nil
}

// AllowlistEnv builds an environment allowlist for the bridge process from
// the current process environment. It keeps essential vars (PATH, HOME, USER,
// SHELL, TMPDIR, PI_CODING_AGENT_DIR), locale vars (LC_*, LANG), and any
// extra named vars (such as provider API keys).
//
// The returned slice is suitable for passing to Bridge.SetEnvAllowlist.
// When no extra keys are needed, callers may also pass a manually constructed
// slice of "KEY=VALUE" pairs.
//
// Example:
//
//	bridge.SetEnvAllowlist(bridge.AllowlistEnv("ANTHROPIC_API_KEY"))
func AllowlistEnv(extraKeys ...string) []string {
	keep := map[string]bool{
		"PATH":                true,
		"HOME":                true,
		"USER":                true,
		"SHELL":               true,
		"TMPDIR":              true,
		"PI_CODING_AGENT_DIR": true,
	}
	for _, k := range extraKeys {
		keep[k] = true
	}

	var env []string
	for _, e := range os.Environ() {
		key, _, _ := strings.Cut(e, "=")
		if keep[key] || strings.HasPrefix(key, "LC_") || key == "LANG" {
			env = append(env, e)
		}
	}
	return env
}
