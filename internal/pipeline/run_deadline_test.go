package pipeline

import (
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// A run carries the configured cap plus grace, so the pipeline cap fires first.
func TestRunRequest_DeadlineIsConfiguredCapPlusGrace(t *testing.T) {
	s := &Service{config: safetyCapConfig(17)}
	got := s.runRequest(bridge.Request{Command: "query"}).ExecuteDeadline
	if want := 17*time.Minute + runDeadlineGrace; got != want {
		t.Fatalf("run ExecuteDeadline = %s, want %s", got, want)
	}
}

// Without config the run uses the 120-minute default plus the same grace.
func TestRunRequest_DefaultCapWithoutConfig(t *testing.T) {
	s := &Service{}
	got := s.runRequest(bridge.Request{Command: "query"}).ExecuteDeadline
	if want := 120*time.Minute + runDeadlineGrace; got != want {
		t.Fatalf("run ExecuteDeadline = %s, want %s", got, want)
	}
}
