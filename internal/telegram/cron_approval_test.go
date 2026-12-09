package telegram

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/persona"
)

type reviewTestRegistry struct{}

func (reviewTestRegistry) Get(string) *agents.Agent { return nil }

type reviewTestPersona struct{}

func (reviewTestPersona) BuildPrompt() (string, error) { return "base", nil }
func (reviewTestPersona) BuildPromptForUser(int64, persona.UserPromptResolver, bool, string) (string, error) {
	return "base", nil
}

func TestCronApprovalCallbackConfirmsTelebotPayloadForOwner(t *testing.T) {
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	job := cron.CronJob{ID: "job-callback", OwnerUserID: "123", Cwd: t.TempDir(), Prompt: "report"}
	if err := store.CreateJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	runtime := cron.NewBridgeCronRuntime(nil, reviewTestRegistry{}, reviewTestPersona{}, "", "", "")
	reviews := cron.NewApprovalReviews(store, runtime, nil)
	review, err := reviews.Begin(context.Background(), job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	bc := &BotController{cronReviews: reviews, allowedUsers: map[int64]struct{}{123: {}, 999: {}}}
	wrongUser := newTestTelegramContext(999, 0, 999, review.Token)
	wrongUser.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronApproval(wrongUser); err != nil {
		t.Fatal(err)
	}
	if wrongUser.editedText != "" {
		t.Fatal("another user approved the job")
	}
	group := newTestTelegramContext(-1, 0, 123, review.Token)
	group.chat.Type = telebot.ChatGroup
	if err := bc.handleCronApproval(group); err != nil {
		t.Fatal(err)
	}
	if group.editedText != "" {
		t.Fatal("group callback approved the job")
	}
	callback := newTestTelegramContext(123, 0, 123, review.Token)
	callback.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronApproval(callback); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(callback.editedText, "aprovado") {
		t.Fatalf("approval callback did not confirm: %q", callback.editedText)
	}
	if err := reviews.Confirm(context.Background(), review.Token, job.OwnerUserID); err == nil {
		t.Fatal("callback token was not consumed")
	}
}

func TestFormatCronApprovalShowsCompleteReview(t *testing.T) {
	review := &cron.ApprovalReview{
		Job: cron.CronJob{ID: "job-123", OwnerUserID: "42", TargetChatID: 42,
			ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "prepare report"},
		AllowedTools: []string{"Read", "Bash"}, Model: "model-a", Provider: "provider-a",
		Security: bridge.SecurityContext{Cwd: "/workspace", Mode: "block", Profile: "execute_safe"},
	}
	text, err := formatCronApproval(review)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"job-123", "prepare report", "0 9 * * *", "/workspace", "Bash", "MCP", "block", "model-a", "provider-a"} {
		if !strings.Contains(text, want) {
			t.Errorf("review missing %q", want)
		}
	}
}

func TestFormatCronApprovalShowsMCPGrant(t *testing.T) {
	review := &cron.ApprovalReview{
		Job:              cron.CronJob{ID: "job-mcp", OwnerUserID: "42", Prompt: "summarize notebook"},
		MCPServers:       []string{"notebooklm", "vault"},
		MCPConfigHash:    strings.Repeat("a", 64),
		AllowMemoryAdmin: true,
		Security:         bridge.SecurityContext{Profile: "execute_safe", Mode: "block"},
	}
	text, err := formatCronApproval(review)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Servidores MCP: notebooklm, vault",
		"config aaaaaaaaaaaa",
		"Memória admin: sim",
		"ações de instalação",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("review missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "MCP estão bloqueadas") {
		t.Fatalf("review still claims MCP is blocked:\n%s", text)
	}
}

func TestFormatCronApprovalShowsDispatchedRedactedPrompt(t *testing.T) {
	review := &cron.ApprovalReview{
		Job:    cron.CronJob{ID: "job-123", Prompt: "use API key sk-live-secret"},
		Prompt: "use API key [REDACTED]",
	}
	text, err := formatCronApproval(review)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "sk-live-secret") || !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("review did not show the dispatched redacted prompt:\n%s", text)
	}
}

func TestFormatCronApprovalRejectsHiddenOrOversizedContent(t *testing.T) {
	for _, prompt := range []string{strings.Repeat("x", 4000), "text\u202eevil"} {
		review := &cron.ApprovalReview{Job: cron.CronJob{ID: "job", Prompt: prompt}}
		if _, err := formatCronApproval(review); err == nil {
			t.Fatalf("review accepted hidden or oversized content")
		}
	}
}

func TestParseCronApprovalToken(t *testing.T) {
	token := strings.Repeat("ab", 16)
	for name, input := range map[string]string{
		"bare payload":     token,
		"unique prefix":    "\fcron_approve|" + token,
		"plain prefix":     "cron_approve|" + token,
		"unrelated prefix": "other|payload|" + token,
	} {
		t.Run(name, func(t *testing.T) {
			if got := parseCronApprovalToken(input); got != token {
				t.Fatalf("token = %q, want %q", got, token)
			}
		})
	}
}

// This asserts the telebot contract our handler relies on: a registered
// unique handler receives the payload after "\f<unique>|", not the raw string.
func TestTelebotUniqueCallbackDeliversBareToken(t *testing.T) {
	bot, err := telebot.NewBot(telebot.Settings{Offline: true, Synchronous: true})
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("cd", 16)
	var received string
	bot.Handle("\fcron_approve", func(c telebot.Context) error {
		received = c.Data()
		return nil
	})
	bot.ProcessUpdate(telebot.Update{Callback: &telebot.Callback{
		Data:   "\fcron_approve|" + token,
		Sender: &telebot.User{ID: 123},
		Message: &telebot.Message{ID: 1,
			Chat: &telebot.Chat{ID: 123, Type: telebot.ChatPrivate}},
	}})
	if received != token {
		t.Fatalf("unique handler received %q, want bare token %q", received, token)
	}
}
