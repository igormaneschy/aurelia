package cron

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/persona"
	"github.com/igormaneschy/aurelia/internal/security"
)

// --- fakes ---

type fakeBridgeExecutor struct {
	lastReq bridge.Request
	result  *bridge.Event
	err     error
}

func (f *fakeBridgeExecutor) Execute(_ context.Context, req bridge.Request) (*bridge.Event, error) {
	f.lastReq = req
	return f.result, f.err
}

type fakeRegistry struct {
	agents map[string]*agents.Agent
}

func (f *fakeRegistry) Get(name string) *agents.Agent {
	return f.agents[name]
}

type fakePersona struct {
	prompt string
	err    error
}

func (f *fakePersona) BuildPrompt() (string, error) {
	return f.prompt, f.err
}

func (f *fakePersona) BuildPromptForUser(_ int64, _ persona.UserPromptResolver, _ bool, _ string) (string, error) {
	return f.prompt, f.err
}

func testBridgeCronRuntime(executor *fakeBridgeExecutor, registry *fakeRegistry, p *fakePersona, provider, model string) *BridgeCronRuntime {
	r := NewBridgeCronRuntime(nil, registry, p, provider, model)
	r.verifyApproval = func(context.Context, CronJob, bridge.Request) (bool, error) { return true, nil }
	if executor != nil {
		r.execute = executor.Execute
	}
	return r
}

// --- tests ---

func TestBridgeCronRuntime_ExecuteJob(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "daily summary ready"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"news": {
			Name:         "news",
			Model:        "claude-sonnet-4-20250514",
			Prompt:       "You are a news agent.",
			AllowedTools: []string{"web_search"},
		},
	}}
	persona := &fakePersona{prompt: "I am Aurelia."}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	job := CronJob{
		ID:           "job-1",
		AgentName:    "news",
		ScheduleType: "cron",
		CronExpr:     "0 8 * * *",
		Prompt:       "Resumo diario de noticias",
		Active:       true,
	}

	result, err := runtime.ExecuteJob(context.Background(), job)
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}
	if result.Output != "daily summary ready" {
		t.Fatalf("unexpected output: %q", result.Output)
	}

	// Verify bridge request
	if executor.lastReq.Command != "query" {
		t.Fatalf("expected command %q, got %q", "query", executor.lastReq.Command)
	}
	if executor.lastReq.Prompt != "Resumo diario de noticias" {
		t.Fatalf("unexpected prompt: %q", executor.lastReq.Prompt)
	}
	if executor.lastReq.Options.Model != "claude-sonnet-4-20250514" {
		t.Fatalf("unexpected model: %q", executor.lastReq.Options.Model)
	}

	// System prompt should contain persona + agent prompt
	sp := executor.lastReq.Options.SystemPrompt
	if sp == "" {
		t.Fatal("system prompt is empty")
	}
	if !contains(sp, "I am Aurelia.") {
		t.Fatalf("system prompt missing persona: %q", sp)
	}
	if !contains(sp, "You are a news agent.") {
		t.Fatalf("system prompt missing agent prompt: %q", sp)
	}
}

func TestBridgeCronRuntime_InjectsCronInstructionsForTargetChat(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"news": {Name: "news", Prompt: "news agent", CapabilityProfile: "execute_safe", Cwd: t.TempDir()},
	}}
	persona := &fakePersona{prompt: "I am Aurelia."}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetExePath("/opt/aurelia/bin/aurelia")

	job := CronJob{
		ID:           "job-instr",
		AgentName:    "news",
		TargetChatID: 4242,
		Prompt:       "Resumo",
	}

	if _, err := runtime.ExecuteJob(context.Background(), job); err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	sp := executor.lastReq.Options.SystemPrompt
	if !contains(sp, "Scheduling Tasks") {
		t.Fatalf("expected cron instructions in system prompt:\n%s", sp)
	}
	if !contains(sp, "--chat-id 4242") {
		t.Fatalf("expected target chat in scheduling instructions:\n%s", sp)
	}
	if !contains(sp, `"/opt/aurelia/bin/aurelia" cron add`) {
		t.Fatalf("expected exePath in scheduling instructions:\n%s", sp)
	}
	if contains(sp, "/cron review") {
		t.Fatalf("scheduling instructions must not advertise /cron review:\n%s", sp)
	}
	if executor.lastReq.Options.CronCLIPath != "/opt/aurelia/bin/aurelia" {
		t.Fatalf("CronCLIPath = %q, want the daemon path for a Bash-capable job", executor.lastReq.Options.CronCLIPath)
	}
}

func TestBridgeCronRuntime_ReadOnlyJobGetsNoSchedulingCLI(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"reader": {Name: "reader", Prompt: "reader agent", CapabilityProfile: "read_only"},
	}}
	runtime := testBridgeCronRuntime(executor, registry, &fakePersona{prompt: "I am Aurelia."}, "", "")
	runtime.SetExePath("/opt/aurelia/bin/aurelia")

	job := CronJob{ID: "job-ro", AgentName: "reader", TargetChatID: 4242, Prompt: "Resumo"}
	if _, err := runtime.ExecuteJob(context.Background(), job); err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if contains(executor.lastReq.Options.SystemPrompt, "Scheduling Tasks") {
		t.Fatalf("read-only job must not be offered the scheduling CLI:\n%s", executor.lastReq.Options.SystemPrompt)
	}
	if executor.lastReq.Options.CronCLIPath != "" {
		t.Fatalf("read-only job must not receive a CLI grant, got %q", executor.lastReq.Options.CronCLIPath)
	}
}

func TestBridgeCronRuntime_NoChatIDSkipsCronInstructions(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetExePath("/opt/aurelia/bin/aurelia")

	// TargetChatID 0 → no scheduling section (can't supply --chat-id).
	if _, err := runtime.ExecuteJob(context.Background(), CronJob{ID: "x", Prompt: "p"}); err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if contains(executor.lastReq.Options.SystemPrompt, "Scheduling Tasks") {
		t.Fatalf("did not expect cron instructions when TargetChatID is 0:\n%s", executor.lastReq.Options.SystemPrompt)
	}
}

func TestBridgeCronRuntime_NoAgent(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "done without agent"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	job := CronJob{
		ID:     "job-2",
		Prompt: "test",
	}

	result, err := runtime.ExecuteJob(context.Background(), job)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != "done without agent" {
		t.Fatalf("output = %q", result.Output)
	}

	// No-agent/no-cwd cron must send an explicit non-empty safe AllowedTools
	// list (nil or empty is omitted by omitempty, causing SDK default fallback).
	req := executor.lastReq
	if len(req.Options.AllowedTools) == 0 {
		t.Fatal("AllowedTools must be non-empty for no-agent/no-cwd cron (nil/empty is omitted by omitempty)")
	}
	for _, tool := range req.Options.AllowedTools {
		if tool == "Read" || tool == "Write" || tool == "Edit" || tool == "Bash" {
			t.Fatalf("no-agent/no-cwd cron must not include tool %q in AllowedTools", tool)
		}
	}
}

func TestExtractCwdFromPrompt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		prompt string
		want   string
	}{
		{
			name:   "standard format with . Run:",
			prompt: "Set cwd to /Volumes/Dados/Workspaces/AutoTradersOMQS. Run: python script.py",
			want:   "/Volumes/Dados/Workspaces/AutoTradersOMQS",
		},
		{
			name:   "with newline after path",
			prompt: "Set cwd to /home/project\nRun the analysis script",
			want:   "/home/project",
		},
		{
			name:   "path at end of string",
			prompt: "Set cwd to /tmp/test",
			want:   "/tmp/test",
		},
		{
			name:   "no Set cwd to prefix",
			prompt: "Run: python script.py",
			want:   "",
		},
		{
			name:   "empty prompt",
			prompt: "",
			want:   "",
		},
		{
			name:   "path with trailing space",
			prompt: "Set cwd to /some/path. Run: test",
			want:   "/some/path",
		},
		{
			name:   "quoted path with spaces",
			prompt: "Set cwd to \"/some/path with spaces\". Run: test",
			want:   "/some/path with spaces",
		},
		{
			name:   "missing delimiter with long trailing prompt",
			prompt: "Set cwd to /some/path " + strings.Repeat("x", maxCronCwdChars+1),
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractCwdFromPrompt(tt.prompt)
			if got != tt.want {
				t.Fatalf("extractCwdFromPrompt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBridgeCronRuntime_NoAgentWithCwdInPrompt(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "executed with cwd from prompt"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	cwd := t.TempDir()

	job := CronJob{
		ID:     "job-cwd",
		Prompt: "Set cwd to " + cwd + ". Run: python funnel_analysis.py",
	}

	result, err := runtime.ExecuteJob(context.Background(), job)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != "executed with cwd from prompt" {
		t.Fatalf("output = %q", result.Output)
	}

	req := executor.lastReq

	// Cwd must be set from the prompt
	if req.Options.Security.Cwd != cwd {
		t.Fatalf("Security.Cwd = %q, want %q", req.Options.Security.Cwd, cwd)
	}

	// Profile must be execute_safe (not observe) so the LLM has Bash/Read/Write
	if req.Options.Security.Profile != "execute_safe" {
		t.Fatalf("Security.Profile = %q, want %q", req.Options.Security.Profile, "execute_safe")
	}

	// Verify execute_safe tools are present
	hasBash := false
	hasRead := false
	for _, t := range req.Options.AllowedTools {
		if t == "Bash" {
			hasBash = true
		}
		if t == "Read" {
			hasRead = true
		}
	}
	if !hasBash {
		t.Fatal("AllowedTools must include Bash for cwd-from-prompt cron")
	}
	if !hasRead {
		t.Fatal("AllowedTools must include Read for cwd-from-prompt cron")
	}
}

func TestBridgeCronRuntime_UsesExplicitJobCwd(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	cwd := t.TempDir()

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:     "job-explicit-cwd",
		Cwd:    cwd,
		Prompt: "Run: python report.py",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if executor.lastReq.Options.Cwd != cwd {
		t.Fatalf("Options.Cwd = %q, want %q", executor.lastReq.Options.Cwd, cwd)
	}
	if executor.lastReq.Options.Security.Profile != "execute_safe" {
		t.Fatalf("Security.Profile = %q, want execute_safe", executor.lastReq.Options.Security.Profile)
	}
}

func TestBridgeCronRuntime_InvalidLongCwdFallsBackSafely(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	// Invalid cwd → validateCronCwd fails → cwd stripped → no agent present.
	// Fallback chain: observe (no tools) → empty tools stripped → nil slice
	// → final guard injects [Glob, LS] + read_only profile.
	// This ensures a broken cwd never silently grants filesystem access.
	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:     "job-long-cwd",
		Cwd:    "/tmp/" + strings.Repeat("x", maxCronCwdChars+1),
		Prompt: "Run: python report.py",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if executor.lastReq.Options.Cwd != "" {
		t.Fatalf("Options.Cwd = %q, want empty for invalid long cwd", executor.lastReq.Options.Cwd)
	}
	if executor.lastReq.Options.Security.Profile != "read_only" {
		t.Fatalf("Security.Profile = %q, want read_only fallback", executor.lastReq.Options.Security.Profile)
	}
}

func TestBridgeCronRuntime_PersistsAgentNameRuntimePath(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	cwd := t.TempDir()
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"reports": {Name: "reports", Cwd: cwd, CapabilityProfile: "execute_safe"},
	}}
	persona := &fakePersona{prompt: "base"}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-agent",
		AgentName: "reports",
		Prompt:    "Run: python report.py",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if executor.lastReq.Options.Cwd != cwd {
		t.Fatalf("Options.Cwd = %q, want agent cwd %q", executor.lastReq.Options.Cwd, cwd)
	}
	if executor.lastReq.Options.Security.AgentName != "reports" {
		t.Fatalf("Security.AgentName = %q, want reports", executor.lastReq.Options.Security.AgentName)
	}
}

func TestBridgeCronRuntime_DefaultModelFallback(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}} // no agent
	persona := &fakePersona{prompt: "base"}

	// defaultProvider empty, defaultModel = "big-pickle"
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "big-pickle")

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:     "job-default-model",
		Prompt: "run report",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if executor.lastReq.Options.Model != "big-pickle" {
		t.Fatalf("Options.Model = %q, want %q", executor.lastReq.Options.Model, "big-pickle")
	}
}

func TestBridgeCronRuntime_DefaultModelFallback_AgentOverrides(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"reports": {Name: "reports", Model: "claude-sonnet-4-20250514"},
	}}
	persona := &fakePersona{prompt: "base"}

	// defaultModel should NOT override agent's explicit model
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "big-pickle")

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-agent-model",
		AgentName: "reports",
		Prompt:    "run report",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	if executor.lastReq.Options.Model != "claude-sonnet-4-20250514" {
		t.Fatalf("Options.Model = %q, want agent model %q",
			executor.lastReq.Options.Model, "claude-sonnet-4-20250514")
	}
}

func TestBridgeCronRuntime_BridgeError(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "error", Message: "timeout"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"test": {Name: "test", Prompt: "test agent"},
	}}
	persona := &fakePersona{prompt: "base"}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	job := CronJob{ID: "job-3", AgentName: "test", Prompt: "test"}

	_, err := runtime.ExecuteJob(context.Background(), job)
	if err == nil {
		t.Fatal("expected error for bridge error event")
	}
	if !contains(err.Error(), "bridge error") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBridgeCronRuntime_BridgeExecuteFailure(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("connection refused")
	executor := &fakeBridgeExecutor{err: expectedErr}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"test": {Name: "test", Prompt: "test agent"},
	}}
	persona := &fakePersona{prompt: "base"}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	job := CronJob{ID: "job-4", AgentName: "test", Prompt: "test"}

	_, err := runtime.ExecuteJob(context.Background(), job)
	if err == nil {
		t.Fatal("expected error")
	}
	if !contains(err.Error(), "bridge execute") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBridgeCronRuntime_PersonaError(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"test": {Name: "test", Prompt: "test agent"},
	}}
	persona := &fakePersona{err: errors.New("file not found")}

	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	job := CronJob{ID: "job-5", AgentName: "test", Prompt: "test"}

	_, err := runtime.ExecuteJob(context.Background(), job)
	if err == nil {
		t.Fatal("expected error for persona failure")
	}
	if !contains(err.Error(), "build persona prompt") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBridgeCronRuntime_Delivers(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "hello"}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{}, &fakePersona{prompt: "test"}, "", "")

	var delivered bool
	runtime.SetDelivery(func(_ context.Context, _ CronJob, result *ExecutionResult, _ error) error {
		delivered = true
		if result.Output != "hello" {
			t.Fatalf("unexpected output in delivery: %q", result.Output)
		}
		return nil
	})

	job := CronJob{ID: "job-n1", TargetChatID: 42, AgentName: "test", Prompt: "test"}
	result, err := runtime.ExecuteJob(context.Background(), job)
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}
	if result.Output != "hello" {
		t.Fatalf("unexpected output: %q", result.Output)
	}
	if !delivered {
		t.Fatal("delivery func was not called")
	}
	if result.DeliveryStatus != DeliveryStatusSuccess {
		t.Fatalf("DeliveryStatus = %q, want %q", result.DeliveryStatus, DeliveryStatusSuccess)
	}
}

func TestBridgeCronRuntime_NilExecute(t *testing.T) {
	t.Parallel()

	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{}, &fakePersona{prompt: "test"}, "", "")
	_, err := runtime.ExecuteJob(context.Background(), CronJob{Prompt: "test"})
	if err == nil {
		t.Fatal("expected error for nil bridge execute")
	}
}

func TestBridgeCronRuntime_PrivilegedProfile_DowngradedWhenNotAllowed(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"priv-agent": {
			Name:              "priv-agent",
			Cwd:               t.TempDir(),
			CapabilityProfile: "privileged",
			AllowedTools:      []string{"Bash", "Read", "Write", "Edit", "Glob", "Grep", "LS"},
		},
	}}
	persona := &fakePersona{prompt: "base"}

	// SecurityConfig with AllowPrivilegedAgents=false (downgrade)
	cfg := &security.SecurityConfig{AllowPrivilegedAgents: false}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetSecurityConfig(cfg)

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-priv",
		AgentName: "priv-agent",
		Prompt:    "run privileged task",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security.Profile != "execute_safe" {
		t.Fatalf("Security.Profile = %q, want %q", req.Options.Security.Profile, "execute_safe")
	}

	// Downgrade must respect the agent's AllowedTools intersection with execute_safe.
	// The agent defined AllowedTools without WebSearch/WebSearchPremium/WebFetch,
	// so the downgraded set must NOT include tools the agent never allowed.
	forbidden := []string{"WebSearch", "WebSearchPremium", "WebFetch"}
	for _, tool := range forbidden {
		for _, got := range req.Options.AllowedTools {
			if got == tool {
				t.Fatalf("downgraded AllowedTools must not include %q (agent never allowed it)", tool)
			}
		}
	}

	// But must include the core tools the agent did allow and that are in execute_safe.
	required := []string{"Read", "Write", "Edit", "Bash", "Grep", "Glob", "LS"}
	for _, tool := range required {
		found := false
		for _, got := range req.Options.AllowedTools {
			if got == tool {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("downgraded AllowedTools must include %q (agent allowed it)", tool)
		}
	}
}

func TestBridgeCronRuntime_PrivilegedProfile_StaysWhenAllowed(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"priv-agent": {
			Name:              "priv-agent",
			Cwd:               t.TempDir(),
			CapabilityProfile: "privileged",
			AllowedTools:      []string{"Bash", "Read", "Write", "Edit", "Glob", "Grep", "LS"},
		},
	}}
	persona := &fakePersona{prompt: "base"}

	// SecurityConfig with AllowPrivilegedAgents=true (allow)
	cfg := &security.SecurityConfig{AllowPrivilegedAgents: true}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetSecurityConfig(cfg)

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-priv-allowed",
		AgentName: "priv-agent",
		Prompt:    "run privileged task",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security.Profile != "privileged" {
		t.Fatalf("Security.Profile = %q, want %q", req.Options.Security.Profile, "privileged")
	}
}

func TestBridgeCronRuntime_PrivilegedProfile_DowngradedWhenNoConfig(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"priv-agent": {
			Name:              "priv-agent",
			Cwd:               t.TempDir(),
			CapabilityProfile: "privileged",
			AllowedTools:      []string{"Bash", "Read", "Write", "Edit", "Glob", "Grep", "LS"},
		},
	}}
	persona := &fakePersona{prompt: "base"}

	// No SetSecurityConfig call → secCfg is nil → downgrade to safe
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-priv-nocfg",
		AgentName: "priv-agent",
		Prompt:    "run privileged task",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security.Profile != "execute_safe" {
		t.Fatalf("Security.Profile = %q, want %q", req.Options.Security.Profile, "execute_safe")
	}
}

func TestBridgeCronRuntime_DowngradeRespectsDisallowedTools(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"priv-agent": {
			Name:              "priv-agent",
			Cwd:               t.TempDir(),
			CapabilityProfile: "privileged",
			AllowedTools:      []string{"Read", "Write", "Edit", "Bash", "Grep", "Glob", "LS"},
			DisallowedTools:   []string{"Edit"},
		},
	}}
	persona := &fakePersona{prompt: "base"}

	cfg := &security.SecurityConfig{AllowPrivilegedAgents: false}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetSecurityConfig(cfg)

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:        "job-disallowed",
		AgentName: "priv-agent",
		Prompt:    "run",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security.Profile != "execute_safe" {
		t.Fatalf("Security.Profile = %q, want execute_safe", req.Options.Security.Profile)
	}

	// DisallowedTools must survive the downgrade
	for _, tool := range req.Options.AllowedTools {
		if tool == "Edit" {
			t.Fatal("Edit must not be in AllowedTools after downgrade (agent disallowed it)")
		}
	}
}

func TestBridgeCronRuntime_ForwardsSensitivePathsAndAllowedOutsideCWD(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}

	cfg := &security.SecurityConfig{
		Mode:                   security.PolicyWarn,
		SensitivePathPatterns:  []string{".env", "secret"},
		AllowedOutsideCWDPaths: []string{"/tmp/external"},
	}
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")
	runtime.SetSecurityConfig(cfg)

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:     "job-cfg-fwd",
		Prompt: "run task",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security == nil {
		t.Fatal("SecurityContext is nil")
	}
	if req.Options.Security.Mode != "warn" {
		t.Errorf("Security.Mode = %q, want warn", req.Options.Security.Mode)
	}
	if len(req.Options.Security.SensitivePaths) != 2 {
		t.Fatalf("SensitivePaths length = %d, want 2:\n%v", len(req.Options.Security.SensitivePaths), req.Options.Security.SensitivePaths)
	}
	if req.Options.Security.SensitivePaths[0] != ".env" {
		t.Errorf("SensitivePaths[0] = %q, want .env", req.Options.Security.SensitivePaths[0])
	}
	if len(req.Options.Security.AllowedOutsideCWD) != 1 {
		t.Fatalf("AllowedOutsideCWD length = %d, want 1:\n%v", len(req.Options.Security.AllowedOutsideCWD), req.Options.Security.AllowedOutsideCWD)
	}
	if req.Options.Security.AllowedOutsideCWD[0] != "/tmp/external" {
		t.Errorf("AllowedOutsideCWD[0] = %q, want /tmp/external", req.Options.Security.AllowedOutsideCWD[0])
	}
}

func TestBridgeCronRuntime_DefaultModeIsBlock(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{
		result: &bridge.Event{Type: "result", Content: "ok"},
	}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	persona := &fakePersona{prompt: "base"}

	// No SetSecurityConfig → defaults → Mode should be "block"
	runtime := testBridgeCronRuntime(executor, registry, persona, "", "")

	_, err := runtime.ExecuteJob(context.Background(), CronJob{
		ID:     "job-default-mode",
		Prompt: "run",
	})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}

	req := executor.lastReq
	if req.Options.Security == nil {
		t.Fatal("SecurityContext is nil")
	}
	if req.Options.Security.Mode != "block" {
		t.Errorf("Security.Mode = %q, want block (default)", req.Options.Security.Mode)
	}
}

// --- helpers ---

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestCronRuntimeLivenessPingFailsBeforeApproval(t *testing.T) {
	t.Parallel()

	runtime := testBridgeCronRuntime(nil, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "")
	approvalCalled := false
	executeCalled := false
	runtime.verifyApproval = func(context.Context, CronJob, bridge.Request) (bool, error) {
		approvalCalled = true
		return true, nil
	}
	runtime.execute = func(context.Context, bridge.Request) (*bridge.Event, error) {
		executeCalled = true
		return &bridge.Event{Type: "result", Content: "ok"}, nil
	}
	runtime.ping = func(context.Context) error { return errors.New("bridge down") }

	_, err := runtime.runJob(context.Background(), CronJob{ID: "job-liveness-fail", ScheduleType: "cron", CronExpr: "0 8 * * *", Prompt: "run"})
	if err == nil || !strings.Contains(err.Error(), "bridge liveness") {
		t.Fatalf("runJob() error = %v, want bridge liveness error", err)
	}
	if approvalCalled {
		t.Fatal("approval was consumed after a failed liveness ping")
	}
	if executeCalled {
		t.Fatal("execute was called after a failed liveness ping")
	}
}

func TestCronRuntimeLivenessPingRunsBeforeApprovalAndExecute(t *testing.T) {
	t.Parallel()

	runtime := testBridgeCronRuntime(nil, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "")
	order := make([]string, 0, 3)
	runtime.ping = func(context.Context) error {
		order = append(order, "ping")
		return nil
	}
	runtime.verifyApproval = func(context.Context, CronJob, bridge.Request) (bool, error) {
		order = append(order, "approval")
		return true, nil
	}
	runtime.execute = func(context.Context, bridge.Request) (*bridge.Event, error) {
		order = append(order, "execute")
		return &bridge.Event{Type: "result", Content: "ok"}, nil
	}

	if _, err := runtime.runJob(context.Background(), CronJob{ID: "job-liveness-ok", ScheduleType: "cron", CronExpr: "0 8 * * *", Prompt: "run"}); err != nil {
		t.Fatalf("runJob() error = %v", err)
	}
	if len(order) != 3 || order[0] != "ping" || order[1] != "approval" || order[2] != "execute" {
		t.Fatalf("order = %#v, want ping, approval, execute", order)
	}
}

func TestBridgeCronRuntime_MapsVerifiedExecutionMetrics(t *testing.T) {
	t.Parallel()

	executor := &fakeBridgeExecutor{result: &bridge.Event{
		Type:    "result",
		Content: "done",
		ExecutionMetrics: &bridge.ExecutionMetrics{
			Version:      bridge.ExecutionMetricsVersion,
			InputTokens:  900,
			OutputTokens: 100,
			Turns:        2,
		},
	}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "")

	result, err := runtime.ExecuteJob(context.Background(), CronJob{ID: "job-metrics", Prompt: "report"})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}
	if result.MetricsVersion != 1 {
		t.Fatalf("MetricsVersion = %d, want 1", result.MetricsVersion)
	}
	if result.Turns != 2 {
		t.Fatalf("Turns = %d, want 2", result.Turns)
	}
	if result.InputTokens != 900 || result.OutputTokens != 100 {
		t.Fatalf("tokens = (%d, %d), want (900, 100)", result.InputTokens, result.OutputTokens)
	}
	if total := result.InputTokens + result.OutputTokens; total != 1000 {
		t.Fatalf("total tokens = %d, want 1000", total)
	}
}

func TestBridgeCronRuntime_DoesNotFallBackToCumulativeEventStats(t *testing.T) {
	t.Parallel()

	// Cumulative session counters from a resumed session are present, but no
	// verified per-execution delta was attached: cron must keep usage unknown
	// instead of recording cumulative consumption or estimating turns.
	executor := &fakeBridgeExecutor{result: &bridge.Event{
		Type:         "result",
		Content:      "done",
		NumTurns:     12,
		InputTokens:  50000,
		OutputTokens: 4000,
	}}
	runtime := testBridgeCronRuntime(executor, &fakeRegistry{}, &fakePersona{prompt: "base"}, "", "")

	result, err := runtime.ExecuteJob(context.Background(), CronJob{ID: "job-resumed-unknown", Prompt: "report"})
	if err != nil {
		t.Fatalf("ExecuteJob() error = %v", err)
	}
	if result.MetricsVersion != 0 || result.Turns != 0 || result.InputTokens != 0 || result.OutputTokens != 0 {
		t.Fatalf("metrics = version:%d turns:%d input:%d output:%d, want all unknown zero",
			result.MetricsVersion, result.Turns, result.InputTokens, result.OutputTokens)
	}
}
