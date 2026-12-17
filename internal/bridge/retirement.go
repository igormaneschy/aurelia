package bridge

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"time"
)

// retireCurrentChild claims the single retirement transition for the active
// child and waits for it when another caller already owns the transition.
func (b *Bridge) retireCurrentChild(killFirst bool, readerWait time.Duration) {
	b.retireChild(nil, killFirst, readerWait)
}

// retireChild retires target only while it is still the active child. A nil
// target means the current child (Stop); a stale target whose replacement is
// active is ignored. The target check and retirement claim share one lock.
func (b *Bridge) retireChild(target *exec.Cmd, killFirst bool, readerWait time.Duration) {
	b.mu.Lock()
	if !b.started || (target != nil && b.cmd != target) {
		b.mu.Unlock()
		return
	}
	if b.retiring {
		retireDone := b.retireDone
		b.mu.Unlock()
		if retireDone != nil {
			<-retireDone
		}
		return
	}
	child := b.cmd
	stdin := b.stdin
	readerDone := b.done
	retireDone := b.beginRetirementLocked()
	b.mu.Unlock()

	b.finishChildRetirement(processRetirement{
		child:      child,
		stdin:      stdin,
		readerDone: readerDone,
		killFirst:  killFirst,
		readerWait: readerWait,
		retireDone: retireDone,
	})
}

// beginRetirementLocked records the single owner of the active child's
// retirement. Callers must hold b.mu.
func (b *Bridge) beginRetirementLocked() chan struct{} {
	retireDone := make(chan struct{})
	b.retiring = true
	b.stopping = true
	b.retireDone = retireDone
	return retireDone
}

type processRetirement struct {
	child      *exec.Cmd
	stdin      io.WriteCloser
	readerDone <-chan struct{}
	killFirst  bool
	readerWait time.Duration
	retireDone chan struct{}
	onDeath    func()
}

func (b *Bridge) completeRetirement(child *exec.Cmd, retireDone chan struct{}, onDeath func()) {
	var invalidatedGeneration uint64
	shouldInvalidate := false
	b.mu.Lock()
	if b.cmd == child && b.retireDone == retireDone {
		b.started = false
		b.stopping = false
		b.cmd = nil
		b.stdin = nil
		b.retiring = false
		b.retireDone = nil
		b.resetStreams()
		invalidatedGeneration = b.childGeneration
		shouldInvalidate = true
	}
	b.mu.Unlock()
	if shouldInvalidate {
		b.cancelCoalescer().invalidateGeneration(invalidatedGeneration, errCancelProcessGone)
	}
	close(retireDone)
	if onDeath != nil {
		notifyBridgeDeath(onDeath)
	}
}

func killBridgeProcess(child *exec.Cmd) bool {
	if child == nil || child.Process == nil {
		return true
	}
	if child.ProcessState != nil {
		return true
	}
	if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		slog.Error("bridge: failed to kill process", "error", err)
		return false
	}
	return true
}

func (b *Bridge) finishChildRetirement(r processRetirement) {
	if r.stdin != nil {
		_ = r.stdin.Close()
	}
	killed := false
	if r.killFirst {
		killed = killBridgeProcess(r.child)
	}
	if !waitReaderDone(r.readerDone, r.readerWait) {
		slog.Warn("bridge: timeout waiting for reader goroutine, forcing kill")
	}
	if !killed {
		killBridgeProcess(r.child)
	}
	waitBridgeProcess(r.child)
	b.completeRetirement(r.child, r.retireDone, r.onDeath)
}
