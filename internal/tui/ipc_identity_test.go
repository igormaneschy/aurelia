package tui

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
)

func drainTUIStream(msg any, wantStreamID int64) error {
	sr, ok := msg.(*streamReaderMsg)
	if !ok {
		return fmt.Errorf("unexpected command result %T", msg)
	}
	if sr.streamID != wantStreamID {
		return fmt.Errorf("streamID = %d, want %d", sr.streamID, wantStreamID)
	}
	defer func() { _ = sr.reader.Close() }()
	for {
		ev, err := sr.reader.Read()
		if err != nil {
			return err
		}
		if ev.Type == ipc.EventTypeError {
			return fmt.Errorf("server error: %s", ev.Error)
		}
		if ev.Type == ipc.EventTypeStreamEnd {
			return nil
		}
	}
}

func runTUIProjectStateProducer(client *ipc.Client) error {
	msg, ok := fetchTUIProjectState(client, ipc.ReservedTUIChatID)().(tuiProjectStateMsg)
	if !ok {
		return fmt.Errorf("unexpected project_state result")
	}
	if msg.err != nil {
		return msg.err
	}
	if msg.state == nil || msg.state.CWD != "/tmp/fake-project" {
		return fmt.Errorf("unexpected project state: %#v", msg.state)
	}
	return nil
}

func runTUIStatusProducer(client *ipc.Client) error {
	msg, ok := fetchTUIStatus(client, ipc.ReservedTUIChatID, 11)().(tuiStatusMsg)
	if !ok {
		return fmt.Errorf("unexpected status result")
	}
	if msg.err != nil {
		return msg.err
	}
	if msg.seq != 11 || msg.cwd != "/tmp/fake-project" || msg.model != "test-model" {
		return fmt.Errorf("unexpected status: %#v", msg)
	}
	return nil
}

func runTUIHistoryProducer(client *ipc.Client) error {
	msg, ok := fetchTUIHistory(client, ipc.ReservedTUIChatID)().(tuiHistoryMsg)
	if !ok {
		return fmt.Errorf("unexpected history result")
	}
	if msg.err != nil {
		return msg.err
	}
	if len(msg.messages) != 1 || msg.messages[0].Sender != "Igor" || msg.messages[0].Text != "oi" {
		return fmt.Errorf("unexpected history: %#v", msg.messages)
	}
	return nil
}

func runTUISendProducer(client *ipc.Client) error {
	m := Model{ipcClient: client}
	return drainTUIStream(m.submitMessageWithPayload(ipc.ReservedTUIChatID, "hello", nil, nil, 7)(), 7)
}

func runTUICommandProducer(client *ipc.Client) error {
	m := Model{ipcClient: client}
	return drainTUIStream(m.sendCommandToSession(ipc.ReservedTUIChatID, "/help", 8)(), 8)
}

func runTUIModelsProducer(client *ipc.Client) error {
	catalog, err := fetchTUIModelCatalog(client, ipc.ReservedTUIChatID)
	if err != nil {
		return err
	}
	if !containsString(catalog.byProvider["test"], "test-model") {
		return fmt.Errorf("unexpected catalog: %#v", catalog.byProvider)
	}
	return nil
}

func waitForTUIMessage(t *testing.T, messages <-chan recordedTUIMessage) recordedTUIMessage {
	t.Helper()
	select {
	case rec := <-messages:
		return rec
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for IPC message")
		return recordedTUIMessage{}
	}
}

func assertTUIIdentityMessage(t *testing.T, rec recordedTUIMessage, wantType, wantText string, localUID, peerUID int) {
	t.Helper()
	if rec.msg.Type != wantType {
		t.Fatalf("type = %q, want %q", rec.msg.Type, wantType)
	}
	if wantText != "" && rec.msg.Text != wantText {
		t.Fatalf("text = %q, want %q", rec.msg.Text, wantText)
	}
	if rec.msg.ChatID != ipc.ReservedTUIChatID || rec.msg.ThreadID != 0 {
		t.Fatalf("chat/thread = %d/%d, want %d/0", rec.msg.ChatID, rec.msg.ThreadID, ipc.ReservedTUIChatID)
	}
	if rec.msg.UserID != 0 {
		t.Fatalf("user_id = %d, want omitted/zero so server derives identity (local UID %d, peer UID %d)", rec.msg.UserID, localUID, peerUID)
	}
	if _, present := rec.raw["user_id"]; present {
		t.Fatalf("wire payload must omit user_id, got %s", rec.rawJSON)
	}
}

func TestTUIOutgoingIPCMessagesOmitUserIDWithDistinctPeerUID(t *testing.T) {
	localUID := os.Getuid()
	peerUID := localUID + 1
	server, socketPath := startFakeTUIPeerServer(t, peerUID)
	client := ipc.NewClient(socketPath)

	tests := []struct {
		name     string
		wantType string
		wantText string
		run      func(*ipc.Client) error
	}{
		{name: "project_state", wantType: ipc.MsgTypeProjectState, run: runTUIProjectStateProducer},
		{name: "status", wantType: ipc.MsgTypeCommand, wantText: "/status", run: runTUIStatusProducer},
		{name: "history", wantType: ipc.MsgTypeHistory, run: runTUIHistoryProducer},
		{name: "send", wantType: ipc.MsgTypeSend, wantText: "hello", run: runTUISendProducer},
		{name: "command", wantType: ipc.MsgTypeCommand, wantText: "/help", run: runTUICommandProducer},
		{name: "models", wantType: ipc.MsgTypeModels, run: runTUIModelsProducer},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(client); err != nil {
				t.Fatalf("producer failed with client UID %d and server peer UID %d: %v", localUID, peerUID, err)
			}
			rec := waitForTUIMessage(t, server.messages)
			assertTUIIdentityMessage(t, rec, tt.wantType, tt.wantText, localUID, peerUID)
		})
	}
}
