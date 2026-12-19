package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
)

type recordedTUIMessage struct {
	raw     map[string]json.RawMessage
	rawJSON string
	msg     ipc.IPCMessage
}

// fakeTUIPeerServer speaks the IPC JSON-lines protocol on a real Unix socket
// and applies the daemon's peer-auth rule with a configurable peer UID. Tests
// use a peer UID distinct from the local process UID to reproduce a client on
// one host (macOS) talking to a daemon on another host (NAS).
type fakeTUIPeerServer struct {
	peerUID  int
	messages chan recordedTUIMessage
}

func startFakeTUIPeerServer(t *testing.T, peerUID int) (*fakeTUIPeerServer, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "tuiipc")
	if err != nil {
		t.Fatalf("MkdirTemp() error: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socketPath := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("Listen() error: %v", err)
	}
	server := &fakeTUIPeerServer{peerUID: peerUID, messages: make(chan recordedTUIMessage, 16)}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			server.handleConn(conn)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	return server, socketPath
}

func (s *fakeTUIPeerServer) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	line = []byte(strings.TrimSpace(string(line)))
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	var msg ipc.IPCMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return
	}
	s.messages <- recordedTUIMessage{raw: raw, rawJSON: string(line), msg: msg}

	if msg.UserID != 0 && int(msg.UserID) != s.peerUID {
		_ = writeFakeTUIEvents(conn, []ipc.IPCEvent{{
			Type:      ipc.EventTypeError,
			Error:     fmt.Sprintf("authentication failed: user_id %d does not match peer uid %d", msg.UserID, s.peerUID),
			RequestID: msg.RequestID,
		}})
		return
	}
	_ = writeFakeTUIEvents(conn, fakeTUIResponse(msg))
}

func fakeTUIResponse(msg ipc.IPCMessage) []ipc.IPCEvent {
	switch msg.Type {
	case ipc.MsgTypeProjectState:
		return []ipc.IPCEvent{
			{Type: ipc.EventTypeProjectState, Body: `{"cwd":"/tmp/fake-project","binding_source":"test"}`},
			{Type: ipc.EventTypeStreamEnd},
		}
	case ipc.MsgTypeCommand:
		if strings.TrimSpace(msg.Text) == "/status" {
			return []ipc.IPCEvent{
				{Type: ipc.EventTypeMessage, Body: "📂 CWD: \x60/tmp/fake-project\x60\n⚙️ Model: **test-model**"},
				{Type: ipc.EventTypeStreamEnd},
			}
		}
		return []ipc.IPCEvent{{Type: ipc.EventTypeStreamEnd}}
	case ipc.MsgTypeHistory:
		return []ipc.IPCEvent{
			{Type: ipc.EventTypeHistory, Body: `[{"sender":"Igor","text":"oi","timestamp":"2026-12-19T00:00:00Z"}]`},
			{Type: ipc.EventTypeStreamEnd},
		}
	case ipc.MsgTypeModels:
		return []ipc.IPCEvent{
			{Type: ipc.EventTypeModels, Body: `[{"provider":"test","id":"test-model"}]`},
			{Type: ipc.EventTypeStreamEnd},
		}
	case ipc.MsgTypeSend:
		return []ipc.IPCEvent{
			{Type: ipc.EventTypeAck},
			{Type: ipc.EventTypeStreamEnd},
		}
	default:
		return []ipc.IPCEvent{{Type: ipc.EventTypeStreamEnd}}
	}
}

func writeFakeTUIEvents(conn net.Conn, events []ipc.IPCEvent) error {
	w := bufio.NewWriter(conn)
	for _, ev := range events {
		data, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if _, err := w.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	return w.Flush()
}
