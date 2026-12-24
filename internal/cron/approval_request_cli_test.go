package cron

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// The daemon CLI path travels outside SecurityContext, so carrying it must not
// change the approval fingerprint a user reviewed.
func TestApprovalFingerprintIgnoresCronCLIPath(t *testing.T) {
	base := bridge.Request{
		Command: "query",
		Prompt:  "Resumo diário",
		Options: bridge.RequestOptions{
			AllowedTools: []string{"Read", "Bash"},
			Security:     &bridge.SecurityContext{Enabled: true, Profile: "execute_safe", Mode: "block", Cwd: "/work"},
		},
	}
	withPath := base
	withPath.Options.CronCLIPath = "/usr/local/bin/aurelia"

	want, err := approvalRequestFingerprint(base)
	if err != nil {
		t.Fatalf("fingerprint without CLI path: %v", err)
	}
	got, err := approvalRequestFingerprint(withPath)
	if err != nil {
		t.Fatalf("fingerprint with CLI path: %v", err)
	}
	if got != want {
		t.Fatalf("CronCLIPath changed the approval fingerprint: %s != %s", got, want)
	}
}
