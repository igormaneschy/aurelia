package cron

import (
	"context"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
)

// An observe agent that declares Bash has no granted tool once the profile is applied, so the
// request would carry an empty allowlist. Dispatch must stop there, before the bridge.
func TestPrepareJobRequestRejectsEmptyGrantedToolList(t *testing.T) {
	t.Parallel()

	agent := &agents.Agent{Name: "observer", CapabilityProfile: "observe", AllowedTools: []string{"Bash"}}
	runtime := mcpTestRuntime(t, "", agent, nil)
	job := CronJob{ID: "job", AgentName: "observer", Cwd: t.TempDir(), Prompt: "look"}

	request, err := runtime.prepareJobRequest(context.Background(), job)
	if err == nil {
		t.Fatalf("empty granted tool list was prepared for dispatch: %v", request.Options.AllowedTools)
	}
}

// Two requests for the same job on one agent whose deny-list has spare capacity must produce
// the same approval fingerprint, so an approval given for the first still matches the second.
func TestCronJobRequestsShareApprovalFingerprint(t *testing.T) {
	t.Parallel()

	deny := make([]string, 1, 8)
	deny[0] = "Bash"
	agent := &agents.Agent{Name: "writer", CapabilityProfile: "execute_safe", AllowedTools: []string{"Read", "Glob"}, DisallowedTools: deny}
	runtime := mcpTestRuntime(t, "", agent, nil)
	job := CronJob{ID: "job", AgentName: "writer", Cwd: t.TempDir(), Prompt: "summarize"}

	fingerprintOf := func() string {
		t.Helper()
		request, err := runtime.prepareJobRequest(context.Background(), job)
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := approvalRequestFingerprint(request)
		if err != nil {
			t.Fatal(err)
		}
		return fingerprint
	}
	first, second := fingerprintOf(), fingerprintOf()
	if first != second {
		t.Fatalf("fingerprints differ for the same job: %s != %s", first, second)
	}
}
