package telegram

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/security"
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
	if c.editedText != "" {
		t.Fatalf("unknown user tap must not edit the owner's message: %q", c.editedText)
	}
	if !strings.Contains(strings.Join(c.callbackResponses, "|"), "Permissão negada") {
		t.Fatalf("unknown user refusal = %q", c.callbackResponses)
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
	label := cronJobButtonLabel(job, cronViewData{Job: job})
	if !strings.HasPrefix(label, "⏹️") || strings.Contains(label, "⏸️") {
		t.Fatalf("concluded once label = %q", label)
	}
	text := formatCronJobDetail(job, cronViewData{Job: job})
	if !strings.Contains(text, "encerrado") || strings.Contains(text, "pausado") {
		t.Fatalf("concluded once detail = %q", text)
	}
	if !strings.Contains(text, "novo /cron once") {
		t.Fatalf("concluded once detail lacks recreation hint: %q", text)
	}

	bc := testCronMenuController(&fakeCronCommandService{})
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	menu := bc.cronJobActions(c, job, "")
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
	menu := bc.cronJobActions(c, job, "")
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

func TestValidateCronLLMParse_VocabCorrections(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)

	// Dropped content words must flag the parse for activation: the
	// avisar/marcar families, "antes"/"depois", the connector "do" (so
	// "do dia" cannot drop silently) and bare numbers outside clock shape
	// or time-adjacent context ("2026").
	flagged := []struct{ name, msg, prompt string }{
		{"avisar family", "me avise amanhã o João", "o João"},
		{"marcar family", "marcar consulta amanhã às 9h", "consulta"},
		{"do dia", "me lembra amanhã pagar conta do dia", "pagar conta"},
		{"antes", "me lembra antes das 9h revisar emails", "revisar emails"},
		{"bare year", "me lembra amanhã às 9h revisar 2026", "revisar"},
	}
	for _, tc := range flagged {
		t.Run("flag/"+tc.name, func(t *testing.T) {
			t.Parallel()
			parsed := onceParsed(tc.prompt)
			if got := validateCronLLMParse(tc.msg, parsed, now, ""); got != "" {
				t.Errorf("dropped %q: got refusal %q, want pass", tc.name, got)
			}
			if !parsed.NeedsActivation {
				t.Errorf("dropped %q must set NeedsActivation", tc.name)
			}
		})
	}

	// Numbers in clock shape or next to time/date vocabulary keep normal
	// requests complete; the existing daily/every-N shapes stay complete.
	complete := []struct{ name, msg, prompt, expr string }{
		{"every-N hours", "a cada 2 horas revisar emails", "revisar emails", "0 */2 * * *"},
		{"daily 9h", "agenda todo dia às 9h revisar emails", "revisar emails", "0 9 * * *"},
		{"day-adjacent number", "me lembra 5 de janeiro às 9h revisar emails", "revisar emails", ""},
		{"clock tokens", "me lembra às 09:30 revisar emails", "revisar emails", ""},
		{"clock shape", "agenda às 9h30 revisar emails", "revisar emails", "30 9 * * *"},
	}
	for _, tc := range complete {
		t.Run("complete/"+tc.name, func(t *testing.T) {
			t.Parallel()
			var parsed *cronCreateParsed
			if tc.expr == "" {
				parsed = onceParsed(tc.prompt)
			} else {
				parsed = &cronCreateParsed{Type: "cron", CronExpr: tc.expr, Prompt: tc.prompt}
			}
			if got := validateCronLLMParse(tc.msg, parsed, now, ""); got != "" {
				t.Errorf("%s: got refusal %q, want pass", tc.name, got)
			}
			if parsed.NeedsActivation {
				t.Errorf("%s: normal request must stay complete", tc.name)
			}
		})
	}
}

func TestCronMenuList_GroupLabelsHideRawContent(t *testing.T) {
	t.Parallel()

	next := time.Now().Add(time.Hour).UTC()
	jobs := []cron.CronJob{
		{ID: "job-secret", OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7, ScheduleType: "cron", CronExpr: "0 9 * * *",
			Prompt: "enviar api_key = sk-live-1234567890abcdef", NextRunAt: &next},
		{ID: "job-sensitive", OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7, ScheduleType: "cron", CronExpr: "0 9 * * *",
			Prompt: "fazer backup da chave id_rsa", NextRunAt: &next},
		{ID: "job-safe", OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7, ScheduleType: "cron", CronExpr: "0 9 * * *",
			Prompt: "revisar emails do dia", NextRunAt: &next},
	}
	bc := testCronMenuController(&fakeCronCommandService{jobs: jobs})
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatSuperGroup

	if err := bc.sendCronMenuMessage(c, 0, true, ""); err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, row := range firstCronMarkup(c.editedOpts).InlineKeyboard {
		for _, b := range row {
			labels = append(labels, b.Text)
		}
	}
	joined := strings.Join(labels, "|")
	for _, leak := range []string{"sk-live", "id_rsa", "0 9 * * *"} {
		if strings.Contains(joined, leak) {
			t.Errorf("group list label leaks %q: %q", leak, joined)
		}
	}
	if !strings.Contains(joined, "revisar") {
		t.Errorf("safe job label must still show its task prefix: %q", joined)
	}
}

func TestCronMenuDetail_GroupUsesReviewSensitivePaths(t *testing.T) {
	t.Parallel()

	job := cronMenuTestJob("job-detail-sec", false, false)
	job.Prompt = "enviar ~/.ssh para o NAS"
	job.TargetChatID, job.TargetThreadID = 500, 7
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	token := cronMenuToken(job.ID)

	t.Run("review patterns withhold the task", func(t *testing.T) {
		t.Parallel()
		review := activationTestReview(job, "efefefefefefefef", "tok-sec", "execute_safe")
		review.Security.SensitivePaths = []string{".ssh"}
		bc := testActivationController(svc, &fakeCronActivation{review: review})
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatSuperGroup
		if err := bc.sendCronJobMenuMessage(c, token, true, ""); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(c.editedText, ".ssh") {
			t.Fatalf("group detail leaks a sensitive path: %q", c.editedText)
		}
		if !strings.Contains(c.editedText, cronGroupUnsafeTask) {
			t.Fatalf("group detail must withhold the task with a note: %q", c.editedText)
		}
	})

	t.Run("unobtainable review withholds the task", func(t *testing.T) {
		t.Parallel()
		bc := testActivationController(svc, &fakeCronActivation{reviewErr: errors.New("digest failed")})
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatSuperGroup
		if err := bc.sendCronJobMenuMessage(c, token, true, ""); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(c.editedText, "enviar") {
			t.Fatalf("group detail must withhold the task when the review is unavailable: %q", c.editedText)
		}
	})
}

func TestCronDeleteConfirm_GroupHidesIDsAndRawCron(t *testing.T) {
	t.Parallel()

	job := cronMenuTestJob("job-delete-full-id", false, false)
	job.Prompt = "fazer backup da chave id_rsa"
	job.TargetChatID, job.TargetThreadID = 500, 7
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	review := activationTestReview(job, "abababababababab", "tok-del", "execute_safe")
	review.Security.SensitivePaths = []string{"id_rsa"}
	bc := testActivationController(svc, &fakeCronActivation{review: review})
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatSuperGroup

	if err := bc.sendCronDeleteConfirm(c, "100", cronMenuToken(job.ID)); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{job.ID, "0 9 * * *", "id_rsa"} {
		if strings.Contains(c.editedText, leak) {
			t.Errorf("group delete confirmation leaks %q: %q", leak, c.editedText)
		}
	}
	if !strings.Contains(c.editedText, "Excluir") {
		t.Fatalf("delete confirmation missing: %q", c.editedText)
	}
}

// TestCronMenuCallback_AnswersExactlyOnce pins the callback answer
// contract: every branch answers the callback query exactly once — denied
// and group-not-found get an alert, every other branch a silent ack —
// never both.
func TestCronMenuCallback_AnswersExactlyOnce(t *testing.T) {
	t.Parallel()

	jobActive := cronMenuTestJob("job-active", true, true)
	jobActive.TargetChatID, jobActive.TargetThreadID = 42, 7
	jobPaused := cronMenuTestJob("job-paused", false, true)
	jobPaused.TargetChatID, jobPaused.TargetThreadID = 42, 7
	jobPending := cronMenuTestJob("job-pending", false, false)
	jobPending.TargetChatID, jobPending.TargetThreadID = 42, 7
	jobOther := cronMenuTestJob("job-other-topic", true, true)
	jobOther.TargetChatID, jobOther.TargetThreadID = 42, 8
	service := &fakeCronCommandService{jobs: []cron.CronJob{jobActive, jobPaused, jobPending, jobOther}}
	bc := testActivationController(service, &fakeCronActivation{
		review: activationTestReview(jobPending, "abababababababab", "tok-x", "execute_safe"),
	})

	cases := []struct {
		name     string
		data     string
		sender   int64
		group    bool
		wantText string // the single answer's text; "" = silent ack
	}{
		{"denied", "list|0", 200, false, "Permissão negada."},
		{"detail", "detail|" + cronMenuToken("job-active"), 100, false, ""},
		{"list", "list|0", 100, false, ""},
		{"help", "help|0", 100, false, ""},
		{"close", "close|0", 100, false, ""},
		{"pause", "pause|" + cronMenuToken("job-active"), 100, false, ""},
		{"resume", "resume|" + cronMenuToken("job-paused"), 100, false, ""},
		{"delete_confirm", "delete_confirm|" + cronMenuToken("job-active"), 100, false, ""},
		{"activate", "activate|" + cronMenuToken("job-pending") + "|abababababababab", 100, false, ""},
		{"delete", "delete|" + cronMenuToken("job-active"), 100, false, ""},
		{"review in group", "review|" + cronMenuToken("job-active"), 100, true, ""},
		{"revoke without review service", "revoke|" + cronMenuToken("job-pending"), 100, false, ""},
		{"not found in group", "detail|deadbeef", 100, true, "Job não encontrado."},
		{"other chat job in group", "activate|" + cronMenuToken("job-other-topic") + "|x", 100, true, "Job não encontrado."},
	}
	for _, tc := range cases {
		// Sequential on purpose: the cases share one fake service and
		// its call recorders, which are not concurrency-safe.
		t.Run(tc.name, func(t *testing.T) {
			c := newTestTelegramContext(42, 7, tc.sender, tc.data)
			if tc.group {
				c.chat.Type = telebot.ChatSuperGroup
			} else {
				c.chat.Type = telebot.ChatPrivate
			}
			if err := bc.handleCronMenuCallback(c); err != nil {
				t.Fatal(err)
			}
			if len(c.callbackResponses) != 1 {
				t.Fatalf("answers = %v, want exactly one", c.callbackResponses)
			}
			if c.callbackResponses[0] != tc.wantText {
				t.Fatalf("answer = %q, want %q", c.callbackResponses[0], tc.wantText)
			}
		})
	}
}

// TestCronMenuList_GroupLabelsUseConfigPatterns pins the pattern owner:
// group labels use the configured SecurityConfig patterns (replacing the
// defaults), falling back to the defaults only when config is nil/empty.
func TestCronMenuList_GroupLabelsUseConfigPatterns(t *testing.T) {
	t.Parallel()

	next := time.Now().Add(time.Hour).UTC()
	jobs := []cron.CronJob{
		{ID: "job-conf", OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7, ScheduleType: "cron", CronExpr: "0 9 * * *",
			Prompt: "ler o arquivo confidencial agora", NextRunAt: &next},
		{ID: "job-default", OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7, ScheduleType: "cron", CronExpr: "0 9 * * *",
			Prompt: "backup da id_rsa", NextRunAt: &next},
	}
	bc := &BotController{
		cronHandler:  NewCronCommandHandler(&fakeCronCommandService{jobs: jobs}),
		allowedUsers: map[int64]struct{}{100: {}},
		config:       &config.AppConfig{SecurityConfig: security.SecurityConfig{SensitivePathPatterns: []string{"confidencial"}}},
	}
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatSuperGroup

	if err := bc.sendCronMenuMessage(c, 0, true, ""); err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, row := range firstCronMarkup(c.editedOpts).InlineKeyboard {
		for _, b := range row {
			labels = append(labels, b.Text)
		}
	}
	joined := strings.Join(labels, "|")
	if !strings.Contains(joined, "🔒 oculto") || strings.Contains(joined, "confidencial") {
		t.Errorf("custom pattern must withhold the task: %q", joined)
	}
	if !strings.Contains(joined, "id_rsa") {
		t.Errorf("configured patterns replace the defaults; id_rsa job must show its task: %q", joined)
	}
}

// TestCronVocab_CourtesyPhrases pins the courtesy-word removal: only the
// recognized full phrases ("por favor", "da manhã") stay acceptable; the
// bare words must flag the parse.
func TestCronVocab_CourtesyPhrases(t *testing.T) {
	t.Parallel()

	for _, msg := range []string{"agenda todo dia por favor", "agenda todo dia da manhã", "agenda todo dia da tarde"} {
		if !cronMessageHoldsOnlyScheduling(msg) {
			t.Errorf("%q must stay scheduling-only as a recognized phrase", msg)
		}
	}
	for _, msg := range []string{"agenda todo dia obrigado", "agenda todo dia por", "agenda todo dia manhã", "agenda todo dia valeu", "agenda todo dia pode"} {
		if cronMessageHoldsOnlyScheduling(msg) {
			t.Errorf("%q must flag: the bare word is no longer unconditional vocabulary", msg)
		}
	}
}
