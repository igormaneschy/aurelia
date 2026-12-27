package telegram

import (
	"strings"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
)

// TestCronMenuListDistinguishesPendingAndRecordedApproval pins the menu
// list's review-state markers: a pending job shows ⏳ and an approved one
// shows ✅ (the old formatCronJobs text list is gone).
func TestCronMenuListDistinguishesPendingAndRecordedApproval(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{
		jobs: []cron.CronJob{
			{ID: "pending", OwnerUserID: "1001", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report"},
			{ID: "recorded", OwnerUserID: "1001", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", ApprovalRecorded: true},
		},
	}
	bc := &BotController{
		config:      &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
		cronHandler: NewCronCommandHandler(service),
	}
	c := newTestTelegramContext(42, 0, 1001, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.sendCronMenu(c, 0, false); err != nil {
		t.Fatal(err)
	}
	buttons := strings.Join(cronMarkupButtonData(firstCronMarkup(c.sentOpts[0])), "|")
	if !strings.Contains(buttons, "⏳") || !strings.Contains(buttons, "✅") {
		t.Fatalf("menu does not show both review states: %s", buttons)
	}
}
