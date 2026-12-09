package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
)

func TestServerAcceptsRunMessages(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "r.sock")
	server, err := NewServer(socketPath)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	defer server.EnsureClose()

	received := make(chan string, 1)
	server.Handler = func(_ context.Context, msg IPCMessage) ([]IPCEvent, error) {
		received <- msg.Type
		return []IPCEvent{{Type: EventTypeRunList, Body: "[]"}}, nil
	}
	server.Start()

	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatalf("Dial() error: %v", err)
	}
	defer conn.Close()

	data, _ := json.Marshal(IPCMessage{Type: MsgTypeRunList, ChatID: ReservedTUIChatID})
	data = append(data, '\n')
	if _, err := conn.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		t.Fatal("expected response")
	}
	var event IPCEvent
	if err := json.Unmarshal([]byte(scanner.Text()), &event); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if event.Type != EventTypeRunList {
		t.Fatalf("event type = %q, want %q", event.Type, EventTypeRunList)
	}
	if got := <-received; got != MsgTypeRunList {
		t.Fatalf("handler received %q, want %q", got, MsgTypeRunList)
	}
}
