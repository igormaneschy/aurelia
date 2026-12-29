package cron

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

// A job without WebFetch must deny the bridge's web utility tools, or the bridge adds them back.
func TestCronJobWithoutWebFetchDeniesWebToolNames(t *testing.T) {
	t.Parallel()

	configPath := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "notebooklm-mcp"}}}`)
	runtime := mcpTestRuntime(t, configPath, nil, nil)
	job := CronJob{ID: "job", Prompt: "summarize", MCPServers: []string{"notebooklm"}}

	request, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(request.Options.AllowedTools, "WebFetch") {
		t.Fatalf("WebFetch granted to a job that did not ask for it: %v", request.Options.AllowedTools)
	}
	for _, name := range WebToolNames {
		if count := countToolName(request.Options.DisallowedTools, name); count != 1 {
			t.Fatalf("%s denied %d times, want once: %v", name, count, request.Options.DisallowedTools)
		}
	}
}

// A job whose grant keeps WebFetch must not gain the web denials.
func TestCronJobWithWebFetchKeepsWebToolNamesAvailable(t *testing.T) {
	t.Parallel()

	agent := &agents.Agent{Name: "researcher", CapabilityProfile: "execute_safe", AllowedTools: []string{"Read", "WebFetch"}}
	runtime := mcpTestRuntime(t, "", agent, nil)
	job := CronJob{ID: "job", AgentName: "researcher", Cwd: t.TempDir(), Prompt: "summarize"}

	request, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(request.Options.AllowedTools, "WebFetch") {
		t.Fatalf("WebFetch missing from the grant: %v", request.Options.AllowedTools)
	}
	for _, name := range WebToolNames {
		if slices.Contains(request.Options.DisallowedTools, name) {
			t.Fatalf("%s denied for a job that keeps WebFetch: %v", name, request.Options.DisallowedTools)
		}
	}
}

// The approval fingerprint of a request whose lists are unchanged by the web rule must not move.
// The golden value was captured on 2071da7, before the web denial existed.
func TestCronWebRuleKeepsFingerprintForUnchangedRequests(t *testing.T) {
	t.Parallel()

	request := bridge.Request{Command: "query", Prompt: "summarize", Options: bridge.RequestOptions{
		AllowedTools:    []string{"Read", "WebFetch"},
		DisallowedTools: []string{"mcpScript", "mcp"},
		Security:        &bridge.SecurityContext{Enabled: true, Profile: "execute_safe", Mode: "block", RequestSource: "cron"},
	}}
	got, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	const golden = "26e2e16ec8ff58126c2a034d7937bc4cf8ccfaeb327798e58942217683c2f7fd"
	if got != golden {
		t.Fatalf("fingerprint moved: got %s, want %s", got, golden)
	}
}

// Every bridge utility tool except mcp (which has its own grant) must be a web tool here, so a
// new utility tool in the bridge cannot silently escape the denial.
func TestWebToolNamesMatchBridgeUtilityTools(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("../../bridge/index.ts")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`EXTENSION_UTILITY_TOOLS: readonly string\[\] = \[([^\]]*)\]`).FindSubmatch(source)
	if block == nil {
		t.Fatal("EXTENSION_UTILITY_TOOLS not found in bridge/index.ts")
	}
	var utility []string
	for _, m := range regexp.MustCompile(`"([a-z_]+)"`).FindAllSubmatch(block[1], -1) {
		utility = append(utility, string(m[1]))
	}
	for _, name := range utility {
		if name != "mcp" && !slices.Contains(WebToolNames, name) {
			t.Fatalf("bridge utility tool %q is not denied by the cron web rule", name)
		}
	}
	for _, name := range WebToolNames {
		if !slices.Contains(utility, name) {
			t.Fatalf("WebToolNames has %q, which the bridge does not define", name)
		}
	}
	if len(utility) == 0 || strings.TrimSpace(string(block[1])) == "" {
		t.Fatal("parsed an empty utility tool list")
	}
}

func countToolName(names []string, name string) int {
	count := 0
	for _, n := range names {
		if n == name {
			count++
		}
	}
	return count
}
