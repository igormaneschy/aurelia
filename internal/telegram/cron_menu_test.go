package telegram

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func testCronMenuController(service *fakeCronCommandService) *BotController {
	return &BotController{
		cronHandler:  NewCronCommandHandler(service),
		allowedUsers: map[int64]struct{}{100: {}},
	}
}

func cronMenuTestJob(id string, active, approved bool) cron.CronJob {
	next := time.Now().Add(time.Hour).UTC()
	return cron.CronJob{
		ID: id, OwnerUserID: "100", Active: active, ApprovalRecorded: approved,
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "daily report", NextRunAt: &next,
	}
}

func firstCronMarkup(opts []interface{}) *telebot.ReplyMarkup {
	for _, opt := range opts {
		if markup, ok := opt.(*telebot.ReplyMarkup); ok {
			return markup
		}
	}
	return nil
}

func TestSendCronMenuShowsJobsAndActions(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{
		cronMenuTestJob("job-active-approved", true, true),
		cronMenuTestJob("job-paused-pending", false, false),
	}}
	bc := testCronMenuController(service)
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.sendCronMenu(c, 0, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "Jobs cron") || !strings.Contains(c.editedText, "Escolha um job") {
		t.Fatalf("menu text = %q", c.editedText)
	}
	menu := firstCronMarkup(c.editedOpts)
	if menu == nil {
		t.Fatal("menu has no inline keyboard")
	}
	var labels []string
	for _, row := range menu.InlineKeyboard {
		for _, button := range row {
			labels = append(labels, button.Text)
		}
	}
	joined := strings.Join(labels, " | ")
	for _, want := range []string{"job-act", "job-pau", "Novo job", "Fechar"} {
		if !strings.Contains(joined, want) {
			t.Errorf("menu buttons missing %q: %s", want, joined)
		}
	}
	for _, row := range menu.InlineKeyboard {
		for _, button := range row {
			if button.Text == "➕ Novo job" || button.Text == "❌ Fechar" {
				if button.Unique != "cron_menu" || button.Data == "" {
					t.Fatalf("button %q has unique=%q data=%q", button.Text, button.Unique, button.Data)
				}
			}
		}
	}
}

func TestCronMenuCallbackPauseAndResume(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{cronMenuTestJob("job-1", true, true)}}
	bc := testCronMenuController(service)

	pause := newTestTelegramContext(100, 0, 100, "pause|"+cronMenuToken("job-1"))
	pause.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(pause); err != nil {
		t.Fatal(err)
	}
	if len(service.pauseByOwnerCalls) != 1 || service.pauseByOwnerCalls[0].jobID != "job-1" {
		t.Fatalf("pause calls = %#v", service.pauseByOwnerCalls)
	}
	if !strings.Contains(pause.editedText, "Job pausado") {
		t.Fatalf("pause text = %q", pause.editedText)
	}

	resume := newTestTelegramContext(100, 0, 100, "resume|"+cronMenuToken("job-1"))
	resume.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(resume); err != nil {
		t.Fatal(err)
	}
	if len(service.resumeByOwnerCalls) != 1 || service.resumeByOwnerCalls[0].jobID != "job-1" {
		t.Fatalf("resume calls = %#v", service.resumeByOwnerCalls)
	}
	if !strings.Contains(resume.editedText, "Job retomado") {
		t.Fatalf("resume text = %q", resume.editedText)
	}
}

func TestCronMenuCallbackDeleteNeedsConfirmation(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{cronMenuTestJob("job-1", true, true)}}
	bc := testCronMenuController(service)

	confirm := newTestTelegramContext(100, 0, 100, "delete_confirm|"+cronMenuToken("job-1"))
	confirm.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(confirm); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(confirm.editedText, "Excluir o job") {
		t.Fatalf("confirmation text = %q", confirm.editedText)
	}
	if len(service.deleteByOwnerCalls) != 0 {
		t.Fatal("delete_confirm removed the job without confirmation")
	}

	del := newTestTelegramContext(100, 0, 100, "delete|"+cronMenuToken("job-1"))
	del.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(del); err != nil {
		t.Fatal(err)
	}
	if len(service.deleteByOwnerCalls) != 1 || service.deleteByOwnerCalls[0].jobID != "job-1" {
		t.Fatalf("delete calls = %#v", service.deleteByOwnerCalls)
	}
	if !strings.Contains(del.editedText, "Job removido") || !strings.Contains(del.editedText, "Nenhum job") {
		t.Fatalf("delete result = %q", del.editedText)
	}
}

func TestCronMenuCallbackReviewRequiresPrivateChat(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{cronMenuTestJob("job-1", true, false)}}
	bc := testCronMenuController(service)
	c := newTestTelegramContext(-100, 0, 100, "review|"+cronMenuToken("job-1"))
	c.chat.Type = telebot.ChatGroup

	if err := bc.handleCronMenuCallback(c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(c.editedText), "privada") {
		t.Fatalf("group review was not refused: %q", c.editedText)
	}
}

func TestCronMenuCallbackRejectsUnknownUser(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{cronMenuTestJob("job-1", true, true)}}
	bc := testCronMenuController(service)
	c := newTestTelegramContext(100, 0, 200, "pause|"+cronMenuToken("job-1"))
	c.chat.Type = telebot.ChatPrivate

	if err := bc.handleCronMenuCallback(c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "Permissão negada") {
		t.Fatalf("unknown user result = %q", c.editedText)
	}
	if len(service.pauseByOwnerCalls) != 0 {
		t.Fatal("unknown user paused a job")
	}
}

func TestHandleCronCommandOpensMenu(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{jobs: []cron.CronJob{cronMenuTestJob("job-1", true, true)}}
	bc := testCronMenuController(service)
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	c.message.Text = "/cron"
	c.message.Payload = ""

	if err := bc.handleCronCommand(c); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) == 0 || !strings.Contains(c.sentTexts[0], "Jobs cron") {
		t.Fatalf("menu was not sent: %#v", c.sentTexts)
	}
	if len(c.sentOpts) == 0 || firstCronMarkup(c.sentOpts[0]) == nil {
		t.Fatalf("menu markup was not sent: %#v", c.sentOpts)
	}
}

func TestCronMenuTokenFitsCallbackData(t *testing.T) {
	t.Parallel()

	longID := "scheduled-agent-" + strings.Repeat("a", 80)
	data := "\fcron_menu|delete_confirm|" + cronMenuToken(longID)
	if len(data) > 64 {
		t.Fatalf("callback data has %d bytes, want <= 64: %q", len(data), data)
	}
}

func TestCronMenuCallbackHelpAndClose(t *testing.T) {
	t.Parallel()

	bc := testCronMenuController(&fakeCronCommandService{})
	help := newTestTelegramContext(100, 0, 100, "help|0")
	help.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(help); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.editedText, "Criar jobs") {
		t.Fatalf("help text = %q", help.editedText)
	}

	closeMenu := newTestTelegramContext(100, 0, 100, "close|0")
	closeMenu.chat.Type = telebot.ChatPrivate
	if err := bc.handleCronMenuCallback(closeMenu); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(closeMenu.editedText, "fechado") {
		t.Fatalf("close text = %q", closeMenu.editedText)
	}
}

func TestParseCronMenuCallbackData(t *testing.T) {
	t.Parallel()

	token := cronMenuToken("job-1")
	for name, input := range map[string]string{
		"bare payload":  "pause|" + token,
		"unique prefix": "\fcron_menu|pause|" + token,
		"plain prefix":  "cron_menu|pause|" + token,
	} {
		t.Run(name, func(t *testing.T) {
			parts := parseCronMenuCallbackData(input)
			if len(parts) != 2 || parts[0] != "pause" || parts[1] != token {
				t.Fatalf("parts = %#v", parts)
			}
		})
	}
}

func TestTelebotUniqueCronMenuDeliversBarePayload(t *testing.T) {
	t.Parallel()

	bot, err := telebot.NewBot(telebot.Settings{Offline: true, Synchronous: true})
	if err != nil {
		t.Fatal(err)
	}
	token := cronMenuToken("job-1")
	var received string
	bot.Handle("\fcron_menu", func(c telebot.Context) error {
		received = c.Data()
		return nil
	})
	bot.ProcessUpdate(telebot.Update{Callback: &telebot.Callback{
		Data: "\fcron_menu|pause|" +
			token,
		Sender: &telebot.User{ID: 100},
		Message: &telebot.Message{ID: 1,
			Chat: &telebot.Chat{ID: 100, Type: telebot.ChatPrivate}},
	}})
	if received != "pause|"+token {
		t.Fatalf("unique handler received %q, want bare payload", received)
	}
	parts := parseCronMenuCallbackData(received)
	if len(parts) != 2 || parts[0] != "pause" || parts[1] != token {
		t.Fatalf("parsed parts = %#v", parts)
	}
}

func TestSanitizeCronMenuTextRemovesControlsAndFormat(t *testing.T) {
	t.Parallel()

	got := sanitizeCronMenuText("a" + string(rune(0x202e)) + "b" + string(rune(0x07)) + "c")
	if strings.ContainsRune(got, rune(0x202e)) || strings.ContainsRune(got, rune(0x07)) {
		t.Fatalf("sanitized text still has control/format characters: %q", got)
	}
	if !strings.Contains(got, "ab") || !strings.Contains(got, "c") {
		t.Fatalf("sanitized text lost content: %q", got)
	}
}

func TestCronMenuConcludedOnceIsNotPaused(t *testing.T) {
	t.Parallel()

	runAt := time.Now().Add(-time.Hour).UTC()
	job := cron.CronJob{
		ID: "job-once", OwnerUserID: "100", Active: false, ApprovalRecorded: true,
		ScheduleType: "once", RunAt: &runAt, LastStatus: "success", Prompt: "report",
	}
	label := cronJobButtonLabel(job)
	if !strings.HasPrefix(label, "⏹️") || strings.Contains(label, "⏸️") {
		t.Fatalf("concluded once label = %q", label)
	}
	text := formatCronJobDetail(job)
	if !strings.Contains(text, "encerrado") || strings.Contains(text, "pausado") {
		t.Fatalf("concluded once detail = %q", text)
	}
	if !strings.Contains(text, "novo /cron once") {
		t.Fatalf("concluded once detail lacks recreation hint: %q", text)
	}

	bc := testCronMenuController(&fakeCronCommandService{})
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	menu := bc.cronJobActions(c, job)
	var labels []string
	for _, row := range menu.InlineKeyboard {
		for _, button := range row {
			labels = append(labels, button.Text)
		}
	}
	joined := strings.Join(labels, " | ")
	if strings.Contains(joined, "Retomar") || strings.Contains(joined, "Pausar") {
		t.Fatalf("concluded once offered pause/resume: %s", joined)
	}
	if !strings.Contains(joined, "Excluir") {
		t.Fatalf("concluded once lacks delete: %s", joined)
	}
}

func TestCronMenuPausedRecurringWithoutNextRunOffersResume(t *testing.T) {
	t.Parallel()

	job := cron.CronJob{
		ID: "job-cron", OwnerUserID: "100", Active: false,
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report",
	}
	bc := testCronMenuController(&fakeCronCommandService{})
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	menu := bc.cronJobActions(c, job)
	var labels []string
	for _, row := range menu.InlineKeyboard {
		for _, button := range row {
			labels = append(labels, button.Text)
		}
	}
	if !strings.Contains(strings.Join(labels, " | "), "Retomar") {
		t.Fatalf("paused recurring job did not offer resume: %v", labels)
	}
}
