package ipc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIPCMessageCapabilitiesRoundTrip(t *testing.T) {
	original := IPCMessage{
		Type:         MsgTypeRunAttach,
		ChatID:       ReservedTUIChatID,
		RunID:        "run-123",
		AfterSeq:     7,
		Capabilities: []string{"background_runs", "run_reattach"},
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded IPCMessage
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.RunID != original.RunID || decoded.AfterSeq != original.AfterSeq {
		t.Fatalf("run fields lost: %#v", decoded)
	}
	if len(decoded.Capabilities) != 2 || decoded.Capabilities[0] != "background_runs" {
		t.Fatalf("capabilities lost: %#v", decoded.Capabilities)
	}
}

func TestValidateMessageCapabilities(t *testing.T) {
	valid := IPCMessage{
		Type:         MsgTypeRunList,
		ChatID:       ReservedTUIChatID,
		Capabilities: []string{"background_runs"},
	}
	if err := validateMessage(valid); err != nil {
		t.Fatalf("valid capabilities rejected: %v", err)
	}

	tooMany := valid
	tooMany.Capabilities = make([]string, MaxCapabilities+1)
	for i := range tooMany.Capabilities {
		tooMany.Capabilities[i] = "x"
	}
	if err := validateMessage(tooMany); err == nil || !strings.Contains(err.Error(), "too many capabilities") {
		t.Fatalf("expected too many capabilities error, got %v", err)
	}

	empty := valid
	empty.Capabilities = []string{""}
	if err := validateMessage(empty); err == nil || !strings.Contains(err.Error(), "capability[0]") {
		t.Fatalf("expected empty capability error, got %v", err)
	}

	longRunID := valid
	longRunID.RunID = strings.Repeat("x", MaxRunIDLength+1)
	if err := validateMessage(longRunID); err == nil || !strings.Contains(err.Error(), "run_id too long") {
		t.Fatalf("expected run_id too long error, got %v", err)
	}
}

func TestRunAndCommandEvents(t *testing.T) {
	event := IPCEvent{
		Type:  EventTypeRunState,
		Body:  `{"run_id":"r1","state":"running"}`,
		RunID: "r1",
		Seq:   3,
	}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded IPCEvent
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.RunID != "r1" || decoded.Seq != 3 || decoded.Type != EventTypeRunState {
		t.Fatalf("decoded event = %#v", decoded)
	}
	for _, eventType := range []string{EventTypeRunState, EventTypeRunList, EventTypeRunGap, EventTypeCommandResult} {
		if eventType == "" {
			t.Fatal("event type constant is empty")
		}
	}
}
