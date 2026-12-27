package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func TestRenderCronConfirmation_EscapesHTMLAndHidesUUIDAndCron(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-uuid-secret-123")
	job.Prompt = "revisar <b>emails</b> & arquivos"
	next := time.Now().Add(2 * time.Hour).UTC()
	job.NextRunAt = &next
	v := cronViewData{Job: job, InGroup: false, Now: time.Now(), Loc: time.UTC,
		TZName: "America/Sao_Paulo", HereChatID: 500, HereThreadID: 7}
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	v.Loc = loc

	text := renderCronConfirmation(v, cronConfirmCreatedPending)
	if !strings.Contains(text, "&lt;b&gt;emails&lt;/b&gt; &amp; arquivos") {
		t.Errorf("task not HTML-escaped: %q", text)
	}
	if strings.Contains(text, "job-uuid-secret-123") || strings.Contains(text, "0 9 * * *") {
		t.Errorf("main message leaks UUID or cron: %q", text)
	}
	if !strings.Contains(text, "America/Sao_Paulo") {
		t.Errorf("timezone not named: %q", text)
	}
	if !strings.Contains(text, "neste tópico") {
		t.Errorf("delivery place missing: %q", text)
	}
}

func TestRenderCronConfirmation_UTCFallbackNamesUTC(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-utc")
	v := cronViewData{Job: job, Now: time.Now(), Loc: time.UTC, HereChatID: 500, HereThreadID: 7}
	text := renderCronConfirmation(v, cronConfirmCreatedPending)
	if !strings.Contains(text, "(UTC)") {
		t.Errorf("UTC fallback not named: %q", text)
	}
}

func TestCronTaskSafeForGroup(t *testing.T) {
	t.Parallel()

	clean := activationTestJob("job-clean")
	if !cronTaskSafeForGroup(clean, nil) {
		t.Error("clean task must be group-safe")
	}
	over := activationTestJob("job-over")
	over.Prompt = strings.Repeat("x", cronTaskDisplayLimit+1)
	if cronTaskSafeForGroup(over, nil) {
		t.Error("over-limit task must be unsafe")
	}
	hidden := activationTestJob("job-hidden")
	hidden.Prompt = "revisar\u200bemails"
	if cronTaskSafeForGroup(hidden, nil) {
		t.Error("hidden characters must be unsafe")
	}
	secret := activationTestJob("job-secret")
	secret.Prompt = "api_key = sk-live-1234567890abcdef"
	if cronTaskSafeForGroup(secret, nil) {
		t.Error("secret-matching task must be unsafe")
	}
	sensitive := activationTestJob("job-sensitive")
	sensitive.Prompt = "backup de ~/.ssh/id_rsa para o NAS"
	if cronTaskSafeForGroup(sensitive, []string{"~/.ssh"}) {
		t.Error("sensitive-path task must be unsafe")
	}
}

func TestRenderCronConfirmation_GroupWithholdsUnsafeTask(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-unsafe")
	job.Prompt = "token = sk-live-1234567890abcdef"
	v := cronViewData{Job: job, InGroup: true, Now: time.Now(), Loc: time.UTC,
		HereChatID: 500, HereThreadID: 7}

	pending := renderCronConfirmation(v, cronConfirmCreatedPending)
	if !strings.Contains(pending, cronGroupUnsafeTask) || strings.Contains(pending, "sk-live") {
		t.Errorf("group pending must withhold task: %q", pending)
	}
	if cronActivationOffered(job, v) {
		t.Error("unsafe pending job must not offer Ativar in a group")
	}

	active := renderCronConfirmation(v, cronConfirmCreatedActive)
	if !strings.Contains(active, "criado e ativo") || strings.Contains(active, "sk-live") {
		t.Errorf("active job stays active with withheld task: %q", active)
	}
}

func TestUnsafeGroupTaskAcrossSurfaces(t *testing.T) {
	t.Parallel()
	for name, prompt := range map[string]string{
		"zero-width": "privateMarker\u200btask",
		"bidi":       "privateMarker\u202etask",
		"oversized":  "privateMarker" + strings.Repeat("x", cronTaskDisplayLimit),
		"secret":     "privateMarker token = sk-live-1234567890abcdef",
	} {
		t.Run(name, func(t *testing.T) {
			job := activationTestJob("unsafe-group")
			job.TargetChatID = -1001
			job.Prompt = prompt
			review := activationTestReview(job, "abababababababab", "tok", "execute_safe")
			v := cronViewData{Job: job, InGroup: true, Review: review, Now: time.Now(), Loc: time.UTC,
				HereChatID: job.TargetChatID, HereThreadID: job.TargetThreadID}
			if cronActivationOffered(job, v) {
				t.Error("unsafe group task offered activation")
			}
			for _, state := range []cronConfirmationState{cronConfirmCreatedPending, cronConfirmCreatedActive} {
				assertGroupTaskHidden(t, renderCronConfirmation(v, state))
			}
			checkUnsafeGroupCard(t, job, review)
			checkUnsafeGroupDetail(t, job)
			job.Active, job.ApprovalRecorded = true, true
			checkUnsafeGroupDetail(t, job)
		})
	}
}

func checkUnsafeGroupCard(t *testing.T, job cron.CronJob, review *cron.ApprovalReview) {
	t.Helper()
	rec := &recordingSend{}
	sender := cronCardSender{bc: testCronMenuController(&fakeCronCommandService{}), send: rec}
	err := sender.SendCard(context.Background(), cron.CardMessage{
		Job: job, Review: review, OwnerID: 100, ChatID: job.TargetChatID, ThreadID: job.TargetThreadID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.texts) != 1 || len(rec.markups) != 1 {
		t.Fatal("expected one activation card with controls")
	}
	assertGroupTaskHidden(t, rec.texts[0])
	if strings.Contains(strings.Join(cronMarkupButtonData(rec.markups[0]), "|"), "activate") {
		t.Error("unsafe group card offered activation")
	}
}

func assertGroupTaskHidden(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(text, "privateMarker") || !strings.Contains(text, cronGroupUnsafeTask) {
		t.Error("group must replace the entire unsafe task with the privacy notice")
	}
}

func checkUnsafeGroupDetail(t *testing.T, job cron.CronJob) {
	t.Helper()
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	bc := testActivationController(svc, act)
	group := newTestTelegramContext(job.TargetChatID, job.TargetThreadID, 100, "")
	group.chat.Type = telebot.ChatSuperGroup
	if err := bc.sendCronJobMenuMessage(group, cronMenuToken(job.ID), true, ""); err != nil {
		t.Fatal(err)
	}
	assertGroupTaskHidden(t, group.editedText)
	buttons := strings.Join(cronMarkupButtonData(firstCronMarkup(group.editedOpts)), "|")
	if strings.Contains(buttons, "Ativar") || !strings.Contains(buttons, "Excluir") ||
		strings.Contains(buttons, "Pausar") != job.Active {
		t.Errorf("unexpected group controls for active=%t: %s", job.Active, buttons)
	}
}

func TestCronConfirmationMarkup_States(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-btn")
	job.Active = true
	active := cronMarkupButtonData(cronConfirmationMarkup(job, cronConfirmCreatedActive, ""))
	if !strings.Contains(strings.Join(active, "|"), "Pausar") || strings.Contains(strings.Join(active, "|"), "Ativar") {
		t.Errorf("active buttons = %v", active)
	}
	// A paused job activated here shows Retomar, never Pausar.
	paused := activationTestJob("job-btn-paused")
	pausedButtons := strings.Join(cronMarkupButtonData(cronConfirmationMarkup(paused, cronConfirmActivated, "")), "|")
	if !strings.Contains(pausedButtons, "Retomar") || strings.Contains(pausedButtons, "Pausar") {
		t.Errorf("paused activated buttons = %v", pausedButtons)
	}
	pending := cronMarkupButtonData(cronConfirmationMarkup(job, cronConfirmCreatedPending, "deadbeefdeadbeef"))
	joined := strings.Join(pending, "|")
	if !strings.Contains(joined, "Ativar=activate|"+cronMenuToken(job.ID)+"|deadbeefdeadbeef") {
		t.Errorf("pending buttons lack Ativar+digest: %v", pending)
	}
	noDigest := cronMarkupButtonData(cronConfirmationMarkup(job, cronConfirmCreatedPending, ""))
	if strings.Contains(strings.Join(noDigest, "|"), "Ativar") {
		t.Errorf("pending without digest must omit Ativar: %v", noDigest)
	}
}
func TestMenuDetail_PendingOffersActivateAndRedactsGroup(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-detail")
	job.Cwd = "/home/igormaneschy/secret-project"
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok-d", "execute_safe")}
	bc := testActivationController(svc, act)
	token := cronMenuToken(job.ID)

	private := newTestTelegramContext(500, 7, 100, "")
	private.chat.Type = telebot.ChatPrivate
	if err := bc.sendCronJobMenuMessage(private, token, true, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cronMarkupButtonData(firstCronMarkup(private.editedOpts)), "|"), "Ativar") {
		t.Fatalf("private pending detail lacks Ativar: %q", private.editedText)
	}
	if strings.Contains(private.editedText, "Aguarda ativação") == false {
		t.Fatalf("private pending detail lacks activation explanation: %q", private.editedText)
	}

	group := newTestTelegramContext(500, 7, 100, "")
	group.chat.Type = telebot.ChatSuperGroup
	if err := bc.sendCronJobMenuMessage(group, token, true, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(group.editedText, "/home/igormaneschy/secret-project") {
		t.Fatalf("group detail leaks the directory: %q", group.editedText)
	}
	if !strings.Contains(group.editedText, cronGroupWithheldFields) {
		t.Fatalf("group detail must state withheld fields: %q", group.editedText)
	}
	if !strings.Contains(strings.Join(cronMarkupButtonData(firstCronMarkup(group.editedOpts)), "|"), "Ativar") {
		t.Fatalf("safe pending job must offer Ativar in a group too: %q", group.editedText)
	}
}

func TestRenderCronConfirmation_StaysUnderTelegramLimit(t *testing.T) {
	t.Parallel()

	// The maximum-length plain task displays in full: escaping is identity
	// and the fixed parts leave room under the limit.
	plain := activationTestJob("job-plain")
	plain.Prompt = strings.Repeat("a", cronTaskDisplayLimit)
	vp := cronViewData{Job: plain, Now: time.Now(), Loc: time.UTC, TZName: "UTC",
		HereChatID: 500, HereThreadID: 7,
		Review: activationTestReview(plain, "abababababababab", "tok", "execute_safe")}
	if text := renderCronConfirmation(vp, cronConfirmCreatedPending); len(text) >= cronTelegramMessageLimit || strings.Contains(text, cronTaskTooLongNote) {
		t.Errorf("max plain pending task must display in full under the limit: len %d", len(text))
	}
	if !cronTaskFitsBudget(vp, cronTelegramMessageLimit) {
		t.Error("max plain task must fit: Ativar stays available")
	}

	// The ampersand-heavy task inflates past the limit once escaped: the
	// pending card withholds Ativar and says why, and the active card shows a
	// visibly truncated task — both under the limit, no split entities.
	big := activationTestJob("job-big")
	big.Prompt = strings.Repeat("&", cronTaskDisplayLimit)
	v := cronViewData{Job: big, Now: time.Now(), Loc: time.UTC, TZName: "UTC",
		HereChatID: 500, HereThreadID: 7,
		Review: activationTestReview(big, "abababababababab", "tok", "execute_safe")}

	pending := renderCronConfirmation(v, cronConfirmCreatedPending)
	if len(pending) >= cronTelegramMessageLimit {
		t.Errorf("pending length %d not under %d", len(pending), cronTelegramMessageLimit)
	}
	if !strings.Contains(pending, cronTaskTooLongNote) {
		t.Error("pending task too long must show the too-long note")
	}
	if cronTaskFitsBudget(v, cronTelegramMessageLimit) {
		t.Error("too-long task must not fit")
	}

	active := renderCronConfirmation(v, cronConfirmCreatedActive)
	if len(active) >= cronTelegramMessageLimit {
		t.Errorf("active length %d not under %d", len(active), cronTelegramMessageLimit)
	}
	if !strings.Contains(active, cronTaskTruncatedMarker) {
		t.Error("active job must show a visibly truncated task")
	}
	if strings.Contains(active, strings.Repeat("&", 200)) {
		t.Error("active task not truncated")
	}
}

func TestConfirmCronCreation_TooLongTaskNoAtivar(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-long")
	job.Prompt = strings.Repeat("&", cronTaskDisplayLimit)
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok-l", "execute_safe")}
	bc := testActivationController(svc, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.confirmCronCreation(c, job.ID, "100", false, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 || len(c.sentTexts[0]) >= cronTelegramMessageLimit {
		t.Fatalf("message budget broken: %d texts, first len %d", len(c.sentTexts), len(c.sentTexts[0]))
	}
	if !strings.Contains(c.sentTexts[0], cronTaskTooLongNote) {
		t.Error("too-long pending card must show the too-long note")
	}
	if strings.Contains(strings.Join(cronMarkupButtonData(firstCronMarkup(c.sentOpts[0])), "|"), "Ativar") {
		t.Error("too-long pending task must not offer Ativar")
	}
}

func TestCronTaskFitsBudget_OverDisplayLimitFails(t *testing.T) {
	t.Parallel()

	viewFor := func(prompt string) cronViewData {
		job := activationTestJob("job-fit")
		job.Prompt = prompt
		return cronViewData{Job: job, Now: time.Now(), Loc: time.UTC, TZName: "UTC",
			HereChatID: 500, HereThreadID: 7,
			Review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	}

	// One character over the display limit: the task can never be shown
	// whole in a card, so a pending job must not offer Ativar.
	over := viewFor(strings.Repeat("a", cronTaskDisplayLimit+1))
	if cronTaskFitsBudget(over, cronTelegramMessageLimit) {
		t.Error("a prompt over the display limit must not fit")
	}

	// Far over: the pending card carries the too-long note...
	big := viewFor(strings.Repeat("a", cronTaskDisplayLimit+1000))
	if cronTaskFitsBudget(big, cronTelegramMessageLimit) {
		t.Error("an over-budget task must not fit")
	}
	pending := renderCronConfirmation(big, cronConfirmCreatedPending)
	if !strings.Contains(pending, cronTaskTooLongNote) {
		t.Error("over-budget pending task must carry the too-long note")
	}
	// ...and the note never promises the private review (which also
	// refuses such text): it asks for a shorter task instead.
	if strings.Contains(cronTaskTooLongNote, "revisão privada") || strings.Contains(cronTaskTooLongNote, "/cron review") {
		t.Errorf("the note must not promise the private review: %q", cronTaskTooLongNote)
	}
}

func TestConfirmCronCreation_OverLimitPromptNoAtivar(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-3501")
	job.Prompt = strings.Repeat("a", cronTaskDisplayLimit+1)
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	bc := testActivationController(svc, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.confirmCronCreation(c, job.ID, "100", false, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 {
		t.Fatalf("confirmation texts = %v", c.sentTexts)
	}
	if strings.Contains(strings.Join(cronMarkupButtonData(firstCronMarkup(c.sentOpts[0])), "|"), "Ativar") {
		t.Error("over-limit pending task must not offer Ativar")
	}
}
