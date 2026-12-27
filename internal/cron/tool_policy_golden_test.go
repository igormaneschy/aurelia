package cron

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// goldenToolPolicyRequest is one fixed approval request. Its fingerprint is pinned
// so policy changes that touch approval inputs fail here instead of silently
// invalidating stored cron approvals.
func goldenToolPolicyRequest() bridge.Request {
	return bridge.Request{
		Command: "query",
		Prompt:  "summarise the README",
		Options: bridge.RequestOptions{
			Provider:        "anthropic",
			Model:           "claude-sonnet-5-6",
			Cwd:             "/work/project",
			AllowedTools:    []string{"read", "grep", "find", "ls", "bash"},
			DisallowedTools: []string{"web_search"},
			Security: &bridge.SecurityContext{
				Enabled:           true,
				Profile:           "execute_safe",
				Mode:              "block",
				Cwd:               "/work/project",
				SensitivePaths:    []string{".env", ".ssh/*"},
				AllowedOutsideCWD: []string{"/tmp"},
			},
		},
	}
}

func TestToolPolicyFingerprintGolden(t *testing.T) {
	got, err := approvalRequestFingerprint(goldenToolPolicyRequest())
	if err != nil {
		t.Fatal(err)
	}
	const want = "f3b39c7e4974732e5ab6b0933d7a426a62ea7f2943cd47741f8b811dd95b0aa0"
	if got != want {
		t.Fatalf("approval fingerprint changed: got %q want %q", got, want)
	}
}

func TestToolPolicyFingerprintIgnoresSoftRulesFlag(t *testing.T) {
	base, err := approvalRequestFingerprint(goldenToolPolicyRequest())
	if err != nil {
		t.Fatal(err)
	}
	req := goldenToolPolicyRequest()
	req.Options.SoftRulesEnforced = true
	got, err := approvalRequestFingerprint(req)
	if err != nil {
		t.Fatal(err)
	}
	if got != base {
		t.Fatalf("enforcement stage changed the approval fingerprint: %s != %s", got, base)
	}
}
