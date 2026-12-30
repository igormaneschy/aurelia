package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/session"
)

// integrationToolNames rotates names so the loop detector never sees a
// same-tool spiral or a ping-pong pattern; every input is also distinct.
var integrationToolNames = []string{"Read", "Grep", "Glob", "Bash"}

func distinctToolEvent(i int) bridge.Event {
	return bridge.Event{
		Type:  "tool_use",
		Name:  integrationToolNames[i%len(integrationToolNames)],
		Input: map[string]any{"path": fmt.Sprintf("file-%03d.go", i)},
	}
}

// TestToolCallTracker_NoCountSteerAtThresholds is the behavioral regression for
// LT1. It drives 120 distinct productive tool calls through the real
// ProcessBridgeEvents path, crossing the former 20/50/100 marks, and spies on
// both the model steer hook and user-facing text.
func TestToolCallTracker_NoCountSteerAtThresholds(t *testing.T) {
	const calls = 120
	out := &fakeOutput{}
	var steerMu sync.Mutex
	var steers []string
	detector := newLoopDetector(10, 0, out, func(msg string) {
		steerMu.Lock()
		defer steerMu.Unlock()
		steers = append(steers, msg)
	})
	tracker := &toolCallTracker{}
	s := &Service{output: out}

	ch := make(chan bridge.Event, calls+1)
	for i := 0; i < calls; i++ {
		ch <- distinctToolEvent(i)
	}
	ch <- bridge.Event{Type: "result", Content: "final reply"}
	close(ch)

	outcome := s.ProcessBridgeEvents(10, 0, 99, ch, &recordingProgress{}, "review the repo",
		nil, 1000, false, tracker, detector, nil)

	if outcome != OutcomeSuccess {
		t.Fatalf("outcome = %v, want OutcomeSuccess", outcome)
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	if out.lastReply != "final reply" {
		t.Fatalf("final reply = %q, want %q", out.lastReply, "final reply")
	}
	if len(out.sentTexts) != 0 {
		t.Fatalf("count thresholds must not message the user, got %q", out.sentTexts)
	}
	steerMu.Lock()
	defer steerMu.Unlock()
	if len(steers) != 0 {
		t.Fatalf("count thresholds must not steer the model, got %q", steers)
	}
	if got := tracker.countLocked(); got != calls {
		t.Fatalf("tool count = %d, want %d", got, calls)
	}
	if detector.warned {
		t.Fatal("distinct calls must not trip the loop detector")
	}
}

// completionOutput confirms the run so the test waits for the real Process
// path to finish without sleeping.
type completionOutput struct {
	*fakeOutput
	done     chan struct{}
	doneOnce sync.Once
}

func (c *completionOutput) ConfirmMessage(chatID int64, messageID int) {
	c.fakeOutput.ConfirmMessage(chatID, messageID)
	c.doneOnce.Do(func() { close(c.done) })
}

// budgetedRun wires a Service whose profile is loaded from disk with a legacy
// tool_budget key, and records every steer the executeAsync path sends.
type budgetedRun struct {
	svc    *Service
	out    *completionOutput
	steerM sync.Mutex
	steers []string
}

func newBudgetedRun(t *testing.T, calls int) *budgetedRun {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	profileDir := t.TempDir()
	const profile = "---\nname: budgeted\ndescription: Budgeted profile\npublic: true\ntool_budget: 5\n---\nReview the files."
	if err := os.WriteFile(filepath.Join(profileDir, "budgeted.md"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	resolver, err := profiles.NewResolver("", profileDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, _, err := resolver.ResolveEffectiveForUser("@budgeted review the files", "", 1000, true); err != nil || p == nil || p.Name != "budgeted" {
		t.Fatalf("profile resolution = %v, %v; want the budgeted profile", p, err)
	}
	run := &budgetedRun{out: &completionOutput{fakeOutput: &fakeOutput{}, done: make(chan struct{})}}
	run.svc = &Service{bridge: &bridge.Bridge{}, output: run.out, profiles: resolver, sessions: session.NewStore()}
	run.svc.testBridgeQuery = func(context.Context, bridge.Request) (<-chan bridge.Event, error) {
		ch := make(chan bridge.Event, calls+1)
		for i := 0; i < calls; i++ {
			ch <- distinctToolEvent(i)
		}
		ch <- bridge.Event{Type: "result", Content: "final reply"}
		close(ch)
		return ch, nil
	}
	run.svc.testBridgeExecuteSync = func(_ context.Context, req bridge.Request) (*bridge.Event, error) {
		if req.Command == "steer" {
			run.steerM.Lock()
			run.steers = append(run.steers, req.Prompt)
			run.steerM.Unlock()
		}
		return &bridge.Event{}, nil
	}
	return run
}

// TestProcess_CustomToolBudgetProfileDoesNotIntervene drives a profile that
// still declares a legacy tool_budget through the real entrypoint: Process
// resolves the @profile with the real resolver, then executeAsync runs 30
// distinct calls, past the former budget marks (5 warning, 12 critical).
// Neither the steer hook nor user text may fire.
func TestProcess_CustomToolBudgetProfileDoesNotIntervene(t *testing.T) {
	const calls = 30
	run := newBudgetedRun(t, calls)
	if err := run.svc.Process(10, 0, 99, "@budgeted review the files", nil, 1000, true, ""); err != nil {
		t.Fatalf("Process: %v", err)
	}
	select {
	case <-run.out.done:
	case <-time.After(5 * time.Second):
		t.Fatal("run never confirmed")
	}

	run.out.mu.Lock()
	lastReply, sentTexts := run.out.lastReply, append([]string(nil), run.out.sentTexts...)
	run.out.mu.Unlock()
	if lastReply != "final reply" {
		t.Fatalf("final reply = %q, want %q", lastReply, "final reply")
	}
	if len(sentTexts) != 0 {
		t.Fatalf("legacy tool_budget must not message the user, got %q", sentTexts)
	}
	run.steerM.Lock()
	defer run.steerM.Unlock()
	if len(run.steers) != 0 {
		t.Fatalf("legacy tool_budget must not steer the model, got %q", run.steers)
	}
}
