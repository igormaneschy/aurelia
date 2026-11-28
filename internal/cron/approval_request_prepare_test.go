package cron

import (
	"context"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestPrepareJobRequestDoesNotDispatch(t *testing.T) {
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	job := CronJob{ID: "prepare-job", Cwd: t.TempDir(), Prompt: "report"}
	request, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if executor.lastReq.Command != "" {
		t.Fatal("preparing a job dispatched it to the bridge")
	}
	if request.Command != "query" || request.Options.Security == nil || !request.Options.Security.Enabled {
		t.Fatalf("prepared request missing security: %+v", request)
	}
	if _, err := approvalRequestFingerprint(request); err != nil {
		t.Fatalf("prepared request cannot be reviewed: %v", err)
	}
}
