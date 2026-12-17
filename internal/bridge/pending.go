package bridge

import (
	"fmt"
	"os/exec"
)

// A terminal event settles an unconfirmed cancel, but the ID cannot be reused
// while a cancel message might still be on its way to the process.
type cancelReservation struct {
	generation uint64
	finished   bool
	terminal   bool
}

func (b *Bridge) registerPending(child *exec.Cmd, req Request, stream *requestStream) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != child || !b.started || b.stopping {
		return errCancelProcessGone
	}
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	if b.pending[req.RequestID] != nil || b.canceling[req.RequestID] != nil {
		return fmt.Errorf("bridge: duplicate pending request_id")
	}
	// Don't accumulate unlimited retired IDs on an unresponsive child. The
	// control plane remains available to settle existing reservations.
	if commandReservesCancel(req.Command) && len(b.canceling) >= maxActiveRequestStreams {
		return fmt.Errorf("bridge: too many unconfirmed cancellations")
	}
	b.pending[req.RequestID] = stream
	return nil
}

func (b *Bridge) streamForEvent(child *exec.Cmd, id string, terminal bool) *requestStream {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != child {
		return nil
	}
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	stream := b.pending[id]
	if !terminal {
		return stream
	}
	delete(b.pending, id)
	if reservation := b.canceling[id]; reservation != nil {
		reservation.terminal = true
		if reservation.finished {
			delete(b.canceling, id)
		}
	}
	return stream
}

// Modify only this stream; an old proxy must not remove a replacement with
// the same ID. Detaching stops local delivery and releases the stream budget.
func (b *Bridge) detachPending(id string, stream *requestStream, reserveForCancel bool) *cancelReservation {
	var generation uint64
	if reserveForCancel {
		b.mu.Lock()
		generation = b.childGeneration
		b.mu.Unlock()
	}
	b.pendingMu.Lock()
	var reservation *cancelReservation
	if b.pending[id] == stream {
		delete(b.pending, id)
		if reserveForCancel {
			reservation = &cancelReservation{generation: generation}
			if b.canceling == nil {
				b.canceling = make(map[string]*cancelReservation)
			}
			b.canceling[id] = reservation
		}
	}
	b.pendingMu.Unlock()
	stream.close()
	return reservation
}

func (b *Bridge) completeCancellation(id string, reservation *cancelReservation, confirmed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	if b.canceling[id] != reservation {
		return // the original child exited and its reservation was discarded
	}
	if reservation.generation != 0 && reservation.generation != b.childGeneration {
		return // a successor generation owns the ID now
	}
	if confirmed || reservation.terminal {
		delete(b.canceling, id)
	} else {
		reservation.finished = true
	}
}

func (b *Bridge) resetStreams() {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	for _, stream := range b.pending {
		stream.close()
	}
	clear(b.pending)
	clear(b.canceling)
}
