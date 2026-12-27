package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/cron"
)

// The permission summary is shared by group and private views, so it never
// carries the directory; the private confirmation prints it on its own line.
func TestCronPermissionSummaryNeverCarriesDirectory(t *testing.T) {
	review := &cron.ApprovalReview{Security: bridge.SecurityContext{Profile: "execute_safe", Cwd: "/work/proj"}}
	if summary := cronPermissionSummary(review); strings.Contains(summary, "/work/proj") {
		t.Fatalf("permission summary must not carry the directory, got:\n%s", summary)
	}
}

func TestCronPermissionSummaryOmitsDirectoryWhenUnset(t *testing.T) {
	review := &cron.ApprovalReview{Security: bridge.SecurityContext{Profile: "observe"}}
	if summary := cronPermissionSummary(review); strings.Contains(summary, "Diretório") {
		t.Fatalf("no directory must mean no directory line, got:\n%s", summary)
	}
}
