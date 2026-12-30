package ipc

import (
	"net"
	"testing"
	"time"
)

// deadlineRecorder records SetReadDeadline calls on a stub connection; no I/O happens.
type deadlineRecorder struct {
	net.Conn
	deadlines []time.Time
}

func (r *deadlineRecorder) SetReadDeadline(t time.Time) error {
	r.deadlines = append(r.deadlines, t)
	return nil
}

var idleTestStart = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func newIdleTestDeadline(conn net.Conn) *idleDeadline {
	return &idleDeadline{conn: conn, now: func() time.Time { return idleTestStart }, timeout: 30 * time.Minute}
}

func lastDeadline(t *testing.T, rec *deadlineRecorder) time.Time {
	t.Helper()
	if len(rec.deadlines) == 0 {
		t.Fatal("no deadline was set")
	}
	return rec.deadlines[len(rec.deadlines)-1]
}

// An idle connection gets the silence window measured from the controlled clock.
func TestIdleDeadline_IdleConnectionArmsSilenceWindow(t *testing.T) {
	rec := &deadlineRecorder{}
	d := newIdleTestDeadline(rec)
	d.armIfIdle()
	if got, want := lastDeadline(t, rec), idleTestStart.Add(30*time.Minute); !got.Equal(want) {
		t.Fatalf("idle deadline = %s, want %s", got, want)
	}
}

// A run clears the deadline while in flight, ignores reader re-arming, and re-arms
// the window when it ends.
func TestIdleDeadline_RunClearsDeadlineUntilEnd(t *testing.T) {
	rec := &deadlineRecorder{}
	d := newIdleTestDeadline(rec)
	d.beginRequest(true)
	if got := lastDeadline(t, rec); !got.IsZero() {
		t.Fatalf("deadline during run = %s, want cleared", got)
	}
	before := len(rec.deadlines)
	d.armIfIdle()
	if len(rec.deadlines) != before {
		t.Fatal("reader re-armed the silence window while a run was in flight")
	}
	d.endRequest(true)
	if got, want := lastDeadline(t, rec), idleTestStart.Add(30*time.Minute); !got.Equal(want) {
		t.Fatalf("deadline after run = %s, want %s", got, want)
	}
}

// Non-run requests never clear the window, so their handlers stay bounded.
func TestIdleDeadline_NonRunRequestKeepsSilenceWindow(t *testing.T) {
	rec := &deadlineRecorder{}
	d := newIdleTestDeadline(rec)
	d.beginRequest(false)
	d.endRequest(false)
	if len(rec.deadlines) != 0 {
		t.Fatalf("non-run request changed the deadline: %v", rec.deadlines)
	}
	d.armIfIdle()
	for _, got := range rec.deadlines {
		if got.IsZero() {
			t.Fatal("non-run request left the silence window cleared")
		}
	}
}

// Route enumeration: only send and run_attach are exempt; every other message
// type, including unbounded subscribe and upload routes, keeps the window.
func TestIsLongRunMessage_EnumeratesRoutes(t *testing.T) {
	exempt := map[string]bool{MsgTypeSend: true, MsgTypeRunAttach: true}
	all := []string{
		MsgTypeSend, MsgTypeSubscribe, MsgTypeCommand, MsgTypeHistory, MsgTypeSessions,
		MsgTypeSessionCreate, MsgTypeSessionOpen, MsgTypeSessionDelete, MsgTypeSessionRename,
		MsgTypeProjectState, MsgTypeModels, MsgTypeRunList, MsgTypeRunAttach, MsgTypeRunCancel,
		MsgTypeUploadBegin, MsgTypeUploadChunk, MsgTypeUploadEnd, MsgTypeUploadAbort,
		MsgTypeFileDownload, MsgTypeFileList,
	}
	for _, msgType := range all {
		if got := isLongRunMessage(msgType); got != exempt[msgType] {
			t.Fatalf("isLongRunMessage(%q) = %t, want %t", msgType, got, exempt[msgType])
		}
	}
}
