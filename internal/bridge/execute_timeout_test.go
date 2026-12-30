package bridge

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A request that is not a pipeline run keeps the 30-minute proxy deadline.
func TestExecuteDeadlineFor_NonRunRequestKeeps30Minutes(t *testing.T) {
	if got := executeDeadlineFor(Request{Command: "stats"}); got != 30*time.Minute {
		t.Fatalf("executeDeadlineFor(non-run) = %s, want 30m0s", got)
	}
}

// A pipeline run carries its own deadline, which applies to that request only.
func TestExecuteDeadlineFor_RunRequestUsesItsOwnDeadline(t *testing.T) {
	if got := executeDeadlineFor(Request{Command: "query", ExecuteDeadline: 18 * time.Minute}); got != 18*time.Minute {
		t.Fatalf("executeDeadlineFor(run) = %s, want 18m0s", got)
	}
	if got := executeDeadlineFor(Request{Command: "stats"}); got != 30*time.Minute {
		t.Fatalf("a run deadline leaked into a later non-run request: %s", got)
	}
}

// The proxy deadline is local policy and must never reach the TS bridge.
func TestRequestExecuteDeadlineIsNotSentToBridge(t *testing.T) {
	data, err := json.Marshal(Request{Command: "query", ExecuteDeadline: time.Minute})
	if err != nil {
		t.Fatalf("Marshal() error: %v", err)
	}
	if strings.Contains(string(data), "deadline") || strings.Contains(string(data), "Deadline") {
		t.Fatalf("execute deadline leaked into the bridge payload: %s", data)
	}
}
