package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func TestFormatCronApprovalListsEachGrantedTool(t *testing.T) {
	review := &cron.ApprovalReview{
		Job:           cron.CronJob{ID: "job-tools", OwnerUserID: "42", Prompt: "agenda"},
		AllowedTools:  []string{"mcp"},
		MCPServers:    []string{"google"},
		MCPTools:      map[string][]string{"google": {"calendar_get_event", "calendar_list_events"}},
		MCPConfigHash: strings.Repeat("a", 64),
	}
	text, err := formatCronApproval(review)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  - google/calendar_get_event", "  - google/calendar_list_events", "Com grant por ferramenta"} {
		if !strings.Contains(text, want) {
			t.Fatalf("card missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "qualquer tool exposta") {
		t.Fatalf("card claims any tool for a per-tool grant:\n%s", text)
	}
}

func TestCronApprovalWarningIsChosenBeforeFormatting(t *testing.T) {
	review := &cron.ApprovalReview{
		Job:           cron.CronJob{ID: "job-quote", OwnerUserID: "42", Prompt: "cite: " + mcpWarningWhole},
		AllowedTools:  []string{"mcp"},
		MCPServers:    []string{"google"},
		MCPTools:      map[string][]string{"google": {"calendar_list_events"}},
		MCPConfigHash: strings.Repeat("a", 64),
	}
	text, err := formatCronApproval(review)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(text, mcpWarningTools); n != 1 {
		t.Fatalf("tool-grant warning appears %d times, want 1:\n%s", n, text)
	}
	if !strings.Contains(text, "cite: "+mcpWarningWhole) {
		t.Fatalf("quoted prompt sentence altered:\n%s", text)
	}
}
