package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func TestCronListDistinguishesPendingAndRecordedApproval(t *testing.T) {
	jobs := []cron.CronJob{
		{ID: "pending", Prompt: "report"},
		{ID: "recorded", Prompt: "report", ApprovalRecorded: true},
	}
	text := formatCronJobs(jobs)
	if !strings.Contains(text, "revisão pendente") || !strings.Contains(text, "revisão registrada") {
		t.Fatalf("cron list does not show both review states: %s", text)
	}
}
