package ipc

import (
	"context"
	"log/slog"
)

// processConnMessage runs one queued message to completion while the connection
// deadline is cleared for long runs. False means a response could not be written.
func (s *Server) processConnMessage(ctx context.Context, cm connMessage, writeLocked func(IPCEvent) error, idle *idleDeadline) bool {
	longRun := isLongRunMessage(cm.msg.Type)
	idle.beginRequest(longRun)
	defer idle.endRequest(longRun)

	emit := func(event IPCEvent) error {
		if event.RequestID == "" && cm.msg.RequestID != "" {
			event.RequestID = cm.msg.RequestID
		}
		return writeLocked(event)
	}
	fail := func(scope string, err error) {
		slog.Warn("ipc: "+scope+" error", "error", err, "request_id", cm.msg.RequestID)
		if e := writeLocked(IPCEvent{Type: EventTypeError, Error: err.Error(), RequestID: cm.msg.RequestID}); e != nil {
			slog.Warn("ipc: write error", "error", e)
		}
	}

	if isUploadMessage(cm.msg.Type) {
		if err := s.handleUpload(cm.msg, emit); err != nil {
			fail("upload handler", err)
		}
		return true
	}
	if s.StreamHandler != nil {
		handlerCtx, handlerCancel := context.WithCancel(ctx)
		defer handlerCancel()
		if err := s.StreamHandler(handlerCtx, cm.msg, emit); err != nil {
			fail("stream handler", err)
		}
		return true
	}
	events, err := s.dispatch(s.ctx, cm.msg)
	if err != nil {
		fail("handler", err)
		return true
	}
	for _, event := range events {
		if e := emit(event); e != nil {
			slog.Warn("ipc: write error", "error", e)
			return false
		}
	}
	return true
}

// isLongRunMessage reports whether a message starts or attaches to a pipeline run.
func isLongRunMessage(msgType string) bool {
	return msgType == MsgTypeSend || msgType == MsgTypeRunAttach
}
