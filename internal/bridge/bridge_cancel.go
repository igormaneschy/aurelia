package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"time"
)

const detachedQueryCancelTimeout = 5 * time.Second

var errCancelProcessGone = errors.New("bridge: query's child is no longer running")

func (b *Bridge) cancelCoalescer() *cancelCoalescer {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancels == nil {
		b.cancels = newCancelCoalescer()
	}
	return b.cancels
}

// cancelChild validates child affinity and returns the child plus its generation.
func (b *Bridge) cancelChild(process *exec.Cmd) (*exec.Cmd, uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if process != nil {
		if !b.started || b.stopping || b.cmd != process {
			return nil, 0, errCancelProcessGone
		}
		return b.cmd, b.childGeneration, nil
	}
	if b.stopping {
		return nil, 0, errCancelProcessGone
	}
	if !b.started {
		if err := b.startLocked(); err != nil {
			return nil, 0, err
		}
	}
	if !b.started || b.cmd == nil {
		return nil, 0, errCancelProcessGone
	}
	return b.cmd, b.childGeneration, nil
}

func cancelRequestError(requestID string, err error) error {
	if errors.Is(err, errCancelProcessGone) {
		return fmt.Errorf("bridge: cancel request %s: expected result, got %w", requestID, err)
	}
	return fmt.Errorf("bridge: cancel request %s: %w", requestID, err)
}

func (b *Bridge) sendCancelRequest(ctx context.Context, child *exec.Cmd, requestID string) error {
	ev, err := b.executeSync(ctx, Request{Command: "cancel", TargetRequestID: requestID}, child)
	if err != nil {
		return err
	}
	if ev.Type == "error" {
		return errors.New(ev.Message)
	}
	if ev.Type != "result" {
		return fmt.Errorf("expected result, got %q", ev.Type)
	}
	return nil
}

// commandReservesCancel keeps request IDs reserved after caller cancellation.
func commandReservesCancel(command string) bool {
	return command == "query" || command == "get-session-stats"
}

func (b *Bridge) cancelDetachedQuery(process *exec.Cmd, id string, reservation *cancelReservation) {
	var confirmed bool
	defer func() { b.completeCancellation(id, reservation, confirmed) }()
	ctx, cancel := context.WithTimeout(context.Background(), detachedQueryCancelTimeout)
	defer cancel()
	err := b.cancelRequest(ctx, id, process)
	confirmed = err == nil
	if err != nil && !errors.Is(err, errCancelProcessGone) {
		// The child may supply an error message; do not persist it here.
		slog.Warn("bridge: best-effort cancellation was not confirmed", "request_id", id)
	}
}

func (b *Bridge) writeRequest(ctx context.Context, child *exec.Cmd, boundedCancel bool, payload []byte) error {
	gate := b.stdinWriteGate()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	stdin, err := b.requestPipe(child)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if boundedCancel {
		reset, err := setCancelWriteDeadline(ctx, stdin)
		if err != nil {
			return err
		}
		defer reset()
	}
	if _, err := stdin.Write(append(payload, '\n')); err != nil {
		return fmt.Errorf("bridge: write request: %w", err)
	}
	return nil
}

func (b *Bridge) stdinWriteGate() chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.writeGate == nil {
		b.writeGate = make(chan struct{}, 1)
	}
	return b.writeGate
}

// Snapshot the pipe and process together. A racing Stop closes this pipe, not
// the replacement, and can unblock a write without waiting for the writer.
func (b *Bridge) requestPipe(child *exec.Cmd) (io.Writer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.started || b.stopping || b.cmd != child {
		return nil, errCancelProcessGone
	}
	return b.stdin, nil
}

func setCancelWriteDeadline(ctx context.Context, stdin io.Writer) (func(), error) {
	deadline, hasDeadline := ctx.Deadline()
	pipe, canSetDeadline := stdin.(interface{ SetWriteDeadline(time.Time) error })
	if !hasDeadline || !canSetDeadline {
		return nil, errors.New("bridge: cancel requires a pipe with write deadlines")
	}
	if err := pipe.SetWriteDeadline(deadline); err != nil {
		return nil, fmt.Errorf("bridge: set cancel write deadline: %w", err)
	}
	// Only the small cancel record gets a write deadline; a timeout on a
	// large query could leave a partial NDJSON record in the pipe.
	return func() { _ = pipe.SetWriteDeadline(time.Time{}) }, nil
}
