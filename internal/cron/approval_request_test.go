package cron

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestApprovalRequestFingerprintBindsEffectiveRequest(t *testing.T) {
	request := bridge.Request{Command: "query", Prompt: "report", Options: bridge.RequestOptions{
		Cwd: "/workspace", Model: "model-a", Provider: "provider-a", SystemPrompt: "system",
		AllowedTools: []string{"Read", "Bash"}, DisallowedTools: []string{"mcp"},
		Security: &bridge.SecurityContext{Enabled: true, Profile: "execute_safe", Mode: "block", Cwd: "/workspace"},
	}}
	original, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]func(*bridge.Request){
		"prompt":         func(r *bridge.Request) { r.Prompt = "other" },
		"model":          func(r *bridge.Request) { r.Options.Model = "model-b" },
		"provider":       func(r *bridge.Request) { r.Options.Provider = "provider-b" },
		"cwd":            func(r *bridge.Request) { r.Options.Cwd = "/other" },
		"tools":          func(r *bridge.Request) { r.Options.AllowedTools = []string{"Read", "Write"} },
		"denied tools":   func(r *bridge.Request) { r.Options.DisallowedTools = nil },
		"profile":        func(r *bridge.Request) { r.Options.Security.Profile = "privileged" },
		"policy mode":    func(r *bridge.Request) { r.Options.Security.Mode = "warn" },
		"outside paths":  func(r *bridge.Request) { r.Options.Security.AllowedOutsideCWD = []string{"/other"} },
		"request source": func(r *bridge.Request) { r.Options.Security.RequestSource = "chat" },
		"mcp servers":    func(r *bridge.Request) { r.Options.Security.AllowedMCPServers = []string{"notebooklm"} },
		"mcp config":     func(r *bridge.Request) { r.Options.Security.MCPConfigHash = "hash" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			copy := request
			security := *request.Options.Security
			copy.Options.Security = &security
			mutate(&copy)
			got, err := approvalRequestFingerprint(copy)
			if err != nil {
				t.Fatal(err)
			}
			if got == original {
				t.Fatalf("changed %s did not invalidate request fingerprint", name)
			}
		})
	}
}

// The assembled system prompt contains persona and global memory, which
// change independently of the reviewed job and permissions. Binding it would
// silently delete approvals the human never saw change.
func TestApprovalRequestFingerprintIgnoresAssembledSystemPrompt(t *testing.T) {
	request := bridge.Request{Command: "query", Prompt: "report", Options: bridge.RequestOptions{
		SystemPrompt: "persona and memory snapshot A",
		AllowedTools: []string{"Read"},
		Security:     &bridge.SecurityContext{Enabled: true, Profile: "read_only"},
	}}
	first, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Options.SystemPrompt = "persona and memory snapshot B"
	second, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("volatile system prompt changed the approval fingerprint")
	}
}

func TestApprovalRequestFingerprintRejectsUnrestrictedRequests(t *testing.T) {
	tests := []bridge.Request{
		{Command: "query"},
		{Command: "query", Options: bridge.RequestOptions{AllowedTools: []string{"Read"}}},
		{Command: "query", Options: bridge.RequestOptions{Security: &bridge.SecurityContext{Enabled: true}}},
		{Command: "query", Options: bridge.RequestOptions{AllowedTools: []string{"Read"}, Security: &bridge.SecurityContext{Enabled: false}}},
	}
	for _, request := range tests {
		if _, err := approvalRequestFingerprint(request); err == nil {
			t.Errorf("accepted unrestricted request: %+v", request.Options)
		}
	}
}

func TestApprovalRequestFingerprintIgnoresTransportID(t *testing.T) {
	request := bridge.Request{Command: "query", RequestID: "first", Options: bridge.RequestOptions{
		AllowedTools: []string{"Read"}, Security: &bridge.SecurityContext{Enabled: true},
	}}
	first, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	request.RequestID = "second"
	second, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("transport ID changed approval fingerprint")
	}
}
