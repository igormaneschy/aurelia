package cron

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Golden values captured on stable/0.73.5 before per-tool grants. A whole-server
// grant must keep both hashes byte-identical, so existing approvals stay valid.
const (
	goldenPlainDefinition = "fd940779ae8af843fa2895a2529d8c1a74cf7cf375d1d76aa81494be482bcad1"
	goldenPlainRequest    = "31423a1823de28cbffbe21e8ffed606e840d72e0cbc4faf58f31a9028cacb933"
)

func TestPlainGrantFingerprintsAreUnchanged(t *testing.T) {
	configPath := writeMCPConfig(t, `{"mcpServers": {"google": {"command": "fake-google"}}}`)
	runtime := mcpTestRuntime(t, configPath, nil, nil)
	job := CronJob{ID: "job-golden", OwnerUserID: "1", TargetChatID: 2, Prompt: "agenda", MCPServers: []string{"google"}}
	req, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if req.Options.Security.AllowedMCPTools != nil {
		t.Fatalf("whole-server grant must not set per-tool grants: %v", req.Options.Security.AllowedMCPTools)
	}
	def, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	rq, err := approvalRequestFingerprint(req)
	if err != nil {
		t.Fatal(err)
	}
	if def != goldenPlainDefinition {
		t.Fatalf("definition fingerprint = %s, want %s", def, goldenPlainDefinition)
	}
	if rq != goldenPlainRequest {
		t.Fatalf("request fingerprint = %s, want %s", rq, goldenPlainRequest)
	}
}

func TestNormalizeMCPServersAcceptsToolGrants(t *testing.T) {
	got, err := normalizeMCPServers([]string{"google/calendar_list_events", " google/calendar_get_event ", "google/calendar_list_events"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"google/calendar_get_event", "google/calendar_list_events"}
	if !slices.Equal(got, want) {
		t.Fatalf("normalized = %v, want %v", got, want)
	}
}

func TestNormalizeMCPServersRejectsInvalidToolGrants(t *testing.T) {
	cases := map[string][]string{
		"whole server with its tool": {"google", "google/calendar_list_events"},
		"wildcard with a tool":       {"*", "google/calendar_list_events"},
		"empty tool":                 {"google/"},
		"empty server":               {"/calendar_list_events"},
		"tool wildcard":              {"google/*"},
		"server wildcard":            {"*/calendar_list_events"},
		"slash inside tool":          {"google/calendar/list"},
		"space inside tool":          {"google/calendar list"},
	}
	for name, servers := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := normalizeMCPServers(servers); err == nil {
				t.Fatalf("normalizeMCPServers(%v) accepted an invalid grant", servers)
			}
		})
	}
}

func TestResolveMCPGrantRejectsUnconfiguredToolServer(t *testing.T) {
	available := map[string]json.RawMessage{"google": json.RawMessage(`{"command":"fake"}`)}
	if _, _, err := resolveMCPGrant([]string{"missing/calendar_list_events"}, available); err == nil {
		t.Fatal("tool grant on an unconfigured server was accepted")
	}
}

func TestToolGrantJobAllowsOnlyTheMCPGateway(t *testing.T) {
	configPath := writeMCPConfig(t, `{"mcpServers": {"google": {"command": "fake-google"}}}`)
	runtime := mcpTestRuntime(t, configPath, nil, nil)
	job := CronJob{ID: "job-tools", OwnerUserID: "1", TargetChatID: 2, Prompt: "agenda", MCPServers: []string{"google/calendar_list_events"}}
	req, err := runtime.prepareJobRequest(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(req.Options.AllowedTools, []string{"mcp"}) {
		t.Fatalf("tool-granted job allowed tools = %v, want only mcp", req.Options.AllowedTools)
	}
	sec := req.Options.Security
	if !slices.Equal(sec.AllowedMCPServers, []string{"google"}) {
		t.Fatalf("allowed servers = %v", sec.AllowedMCPServers)
	}
	if !slices.Equal(sec.AllowedMCPTools["google"], []string{"calendar_list_events"}) {
		t.Fatalf("allowed tools = %v", sec.AllowedMCPTools)
	}
	for _, web := range WebToolNames {
		if !containsToolName(req.Options.DisallowedTools, web) {
			t.Fatalf("web tool %s is not denied for a tool-granted job", web)
		}
	}
}

func TestToolGrantFingerprintDiffersFromWholeServer(t *testing.T) {
	whole, err := approvalFingerprint(CronJob{ID: "j", OwnerUserID: "1", Prompt: "p", MCPServers: []string{"google"}})
	if err != nil {
		t.Fatal(err)
	}
	tool, err := approvalFingerprint(CronJob{ID: "j", OwnerUserID: "1", Prompt: "p", MCPServers: []string{"google/calendar_list_events"}})
	if err != nil {
		t.Fatal(err)
	}
	if whole == tool {
		t.Fatal("per-tool grant has the same definition fingerprint as a whole-server grant")
	}
}

func TestToolGrantInstructionsNameExactTools(t *testing.T) {
	text := buildMCPInstructions(CronJob{MCPServers: []string{"google/calendar_list_events"}})
	for _, want := range []string{`server "google"`, `tool "calendar_list_events"`, "Other tools are not available to this job."} {
		if !strings.Contains(text, want) {
			t.Fatalf("instructions missing %q:\n%s", want, text)
		}
	}
}
