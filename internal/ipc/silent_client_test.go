package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSilentTestRequest(t *testing.T, conn net.Conn, msg IPCMessage) {
	t.Helper()
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal() error: %v", err)
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		t.Fatalf("Write() error: %v", err)
	}
}

func readSilentTestEvent(t *testing.T, conn net.Conn) IPCEvent {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline() error: %v", err)
	}
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		t.Fatalf("no event received: %v", scanner.Err())
	}
	var ev IPCEvent
	if err := json.Unmarshal([]byte(scanner.Text()), &ev); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	return ev
}

// A client that sends one long-run request and then stays silent past readTimeout
// must still receive the terminal event: the in-flight run clears the idle window,
// while EOF and cancellation keep working.
func TestStreamHandler_SilentClientPastReadWindowReceivesFinalEvent(t *testing.T) {
	oldTimeout := readTimeout
	readTimeout = 50 * time.Millisecond
	defer func() { readTimeout = oldTimeout }()

	dir, err := os.MkdirTemp("", "au-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	server, err := NewServer(filepath.Join(dir, "silent.sock"))
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	defer server.EnsureClose()

	started := make(chan struct{})
	release := make(chan struct{})
	server.StreamHandler = func(ctx context.Context, msg IPCMessage, emit func(IPCEvent) error) error {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return emit(IPCEvent{Type: EventTypeMessage, Body: "final"})
	}
	server.Start()

	conn, err := net.Dial("unix", filepath.Join(dir, "silent.sock"))
	if err != nil {
		t.Fatalf("Dial() error: %v", err)
	}
	defer conn.Close()
	writeSilentTestRequest(t, conn, IPCMessage{Type: MsgTypeSend, Text: "long task", RequestID: "req-silent"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not start within 3s")
	}

	// The run is in flight; stay silent well past the idle window.
	time.Sleep(5 * readTimeout)
	close(release)

	ev := readSilentTestEvent(t, conn)
	if ev.Type != EventTypeMessage || ev.Body != "final" || ev.RequestID != "req-silent" {
		t.Fatalf("event = %+v, want final message with propagated request id", ev)
	}
}
