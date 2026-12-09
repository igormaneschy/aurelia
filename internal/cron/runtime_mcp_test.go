package cron

import (
	"context"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/security"
)

func mcpTestRuntime(t *testing.T, configPath string, agent *agents.Agent, secCfg *security.SecurityConfig) *BridgeCronRuntime {
	t.Helper()
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	if agent != nil {
		registry.agents[agent.Name] = agent
	}
	runtime := testBridgeCronRuntime(nil, registry, &fakePersona{prompt: "base"}, "", "", "")
	runtime.SetMCPConfigPath(configPath)
	if secCfg != nil {
		runtime.SetSecurityConfig(secCfg)
	}
	return runtime
}

func TestPrepareJobRequestGrantsApprovedMCPServer(t *testing.T) {
	t.Parallel()

	configPath := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "notebooklm-mcp"}}}`)
	agent := &agents.Agent{Name: "reader", CapabilityProfile: "execute_safe"}
	runtime := mcpTestRuntime(t, configPath, agent, nil)
	job := CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "summarize",
		MCPServers: []string{"notebooklm"},
	}

	request, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !containsToolName(request.Options.AllowedTools, "mcp") {
		t.Fatalf("mcp proxy not allowed: %v", request.Options.AllowedTools)
	}
	if containsToolName(request.Options.DisallowedTools, "mcp") {
		t.Fatalf("mcp proxy still denied: %v", request.Options.DisallowedTools)
	}
	if request.Options.Security == nil || request.Options.Security.RequestSource != "cron" {
		t.Fatalf("request source = %+v", request.Options.Security)
	}
	if got := request.Options.Security.AllowedMCPServers; len(got) != 1 || got[0] != "notebooklm" {
		t.Fatalf("allowed MCP servers = %v", got)
	}
	if len(request.Options.Security.MCPConfigHash) != 64 {
		t.Fatalf("MCP config hash = %q", request.Options.Security.MCPConfigHash)
	}
	if containsToolName(request.Options.AllowedTools, "mcpScript") {
		t.Fatalf("mcpScript granted: %v", request.Options.AllowedTools)
	}
	if !containsToolName(request.Options.AllowedTools, "memory_query") ||
		!containsToolName(request.Options.AllowedTools, "memory_write_page") {
		t.Fatalf("execute_safe extension tools missing: %v", request.Options.AllowedTools)
	}
	if !strings.Contains(request.Options.SystemPrompt, "MCP access") ||
		!strings.Contains(request.Options.SystemPrompt, "notebooklm") {
		t.Fatalf("MCP instructions missing from system prompt:\n%s", request.Options.SystemPrompt)
	}
}

func TestPrepareJobRequestWithoutMCPDeniesProxy(t *testing.T) {
	t.Parallel()

	runtime := mcpTestRuntime(t, "", &agents.Agent{Name: "reader", CapabilityProfile: "read_only"}, nil)
	request, err := runtime.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "read",
	})
	if err != nil {
		t.Fatal(err)
	}
	if containsToolName(request.Options.AllowedTools, "mcp") {
		t.Fatalf("mcp allowed without a grant: %v", request.Options.AllowedTools)
	}
	if !containsToolName(request.Options.DisallowedTools, "mcp") {
		t.Fatalf("mcp not denied: %v", request.Options.DisallowedTools)
	}
	if request.Options.Security.AllowedMCPServers != nil {
		t.Fatalf("allowed MCP servers = %v, want nil", request.Options.Security.AllowedMCPServers)
	}
}

func TestPrepareJobRequestFailsClosedForMissingMCPServer(t *testing.T) {
	t.Parallel()

	configPath := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "notebooklm-mcp"}}}`)
	runtime := mcpTestRuntime(t, configPath, &agents.Agent{Name: "reader", CapabilityProfile: "read_only"}, nil)
	_, err := runtime.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "read",
		MCPServers: []string{"vault"},
	})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("error = %v, want missing server", err)
	}
}

func TestPrepareJobRequestFailsClosedWithoutMCPConfigPath(t *testing.T) {
	t.Parallel()

	runtime := mcpTestRuntime(t, "", &agents.Agent{Name: "reader", CapabilityProfile: "read_only"}, nil)
	_, err := runtime.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "read",
		MCPServers: []string{"notebooklm"},
	})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("error = %v, want missing config", err)
	}
}

func TestPrepareJobRequestMemoryAdminRequiresOptIn(t *testing.T) {
	t.Parallel()

	cfg := security.DefaultConfig()
	cfg.AllowPrivilegedAgents = true
	agent := &agents.Agent{Name: "admin", CapabilityProfile: "privileged"}

	withoutOptIn := mcpTestRuntime(t, "", agent, &cfg)
	request, err := withoutOptIn.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "admin", Cwd: t.TempDir(), Prompt: "maintain",
	})
	if err != nil {
		t.Fatal(err)
	}
	if containsToolName(request.Options.AllowedTools, "memory_delete_page") {
		t.Fatalf("memory admin granted without opt-in: %v", request.Options.AllowedTools)
	}

	withOptIn := mcpTestRuntime(t, "", agent, &cfg)
	request, err = withOptIn.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "admin", Cwd: t.TempDir(), Prompt: "maintain",
		AllowMemoryAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !containsToolName(request.Options.AllowedTools, "memory_delete_page") {
		t.Fatalf("memory admin missing with opt-in: %v", request.Options.AllowedTools)
	}
}

func TestPrepareJobRequestRejectsExplicitMCPWithoutGrant(t *testing.T) {
	t.Parallel()

	agent := &agents.Agent{
		Name: "reader", CapabilityProfile: "read_only",
		AllowedTools: []string{"Read", "mcp"},
	}
	runtime := mcpTestRuntime(t, "", agent, nil)
	_, err := runtime.prepareJobRequest(context.Background(), CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "read",
	})
	if err == nil || !strings.Contains(err.Error(), "no MCP server grant") {
		t.Fatalf("error = %v, want missing grant", err)
	}
}

func TestApprovalRequestFingerprintBindsMCPGrant(t *testing.T) {
	t.Parallel()

	configPath := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "notebooklm-mcp"}}}`)
	runtime := mcpTestRuntime(t, configPath, &agents.Agent{Name: "reader", CapabilityProfile: "read_only"}, nil)
	job := CronJob{
		ID: "job", AgentName: "reader", Cwd: t.TempDir(), Prompt: "read",
		MCPServers: []string{"notebooklm"},
	}
	first, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	firstHash, err := approvalRequestFingerprint(first)
	if err != nil {
		t.Fatal(err)
	}

	changedPath := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "changed"}}}`)
	runtime.SetMCPConfigPath(changedPath)
	second, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	secondHash, err := approvalRequestFingerprint(second)
	if err != nil {
		t.Fatal(err)
	}
	if firstHash == secondHash {
		t.Fatal("MCP configuration change did not change the approval request hash")
	}
}
