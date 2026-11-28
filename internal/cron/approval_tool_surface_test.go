package cron

import (
	"context"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestCronRequestExplicitlyDeniesImplicitMCPProxy(t *testing.T) {
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	request, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job", Cwd: t.TempDir(), Prompt: "report"})
	if err != nil {
		t.Fatal(err)
	}
	denied := strings.ToLower(strings.Join(request.Options.DisallowedTools, ","))
	if !strings.Contains(denied, "mcp") {
		t.Fatalf("implicit MCP proxy not denied: %v", request.Options.DisallowedTools)
	}
}

func TestCronRequestRejectsUnclassifiedAgentTool(t *testing.T) {
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"agent": {Name: "agent", Cwd: t.TempDir(), CapabilityProfile: "execute_safe", AllowedTools: []string{"mcp__service__write"}},
	}}
	runtime := NewBridgeCronRuntime(nil, registry, &fakePersona{prompt: "base"}, "", "", "")
	_, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job", AgentName: "agent", Prompt: "report"})
	if err == nil {
		t.Fatal("unclassified MCP tool was allowed")
	}
}

func TestCronRequestFingerprintDetectsDeniedMCPChange(t *testing.T) {
	request := bridge.Request{Command: "query", Options: bridge.RequestOptions{
		AllowedTools: []string{"Read"}, DisallowedTools: []string{"mcp"},
		Security: &bridge.SecurityContext{Enabled: true},
	}}
	first, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Options.DisallowedTools = nil
	second, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("changing MCP denial did not invalidate approval")
	}
}
