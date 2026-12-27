package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func TestConfirmCronCreation_DirectDefaultPermissionsBornActive(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-direct-1")
	job.Active = true // a created job is active, gated by approval
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "aaaaaaaaaaaaaaaa", "tok1", "execute_safe")}
	bc := testActivationController(svc, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.confirmCronCreation(c, job.ID, "100", true, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(act.beginCalls) != 1 || len(act.confirmCalls) != 1 || act.confirmCalls[0] != "tok1" {
		t.Fatalf("begin=%v confirm=%v", act.beginCalls, act.confirmCalls)
	}
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "criado e ativo") {
		t.Fatalf("active confirmation = %#v", c.sentTexts)
	}
	if so := firstCronSendOptions(c.sentOpts[0]); so == nil || so.ThreadID != 7 {
		t.Fatalf("confirmation not in the originating thread: %#v", c.sentOpts[0])
	}
	if !strings.Contains(strings.Join(cronMarkupButtonData(firstCronMarkup(c.sentOpts[0])), "|"), "Pausar") {
		t.Fatal("active confirmation lacks Pausar")
	}
}

func TestConfirmCronCreation_DirectIneligibleStaysPending(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		apply     func(job *cron.CronJob, review *cron.ApprovalReview)
		profile   string
		wantBegin bool
	}{
		{"privileged profile", func(job *cron.CronJob, r *cron.ApprovalReview) { r.Security.Profile = "privileged" }, "privileged", true},
		{"stored MCP servers", func(job *cron.CronJob, r *cron.ApprovalReview) { job.MCPServers = []string{"github"} }, "execute_safe", false},
		{"stored memory admin", func(job *cron.CronJob, r *cron.ApprovalReview) { job.AllowMemoryAdmin = true }, "execute_safe", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			job := activationTestJob("job-ineligible")
			review := activationTestReview(job, "bbbbbbbbbbbbbbbb", "tok2", tc.profile)
			tc.apply(&job, review)
			review.Job = job
			svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
			act := &fakeCronActivation{review: review}
			bc := testActivationController(svc, act)
			c := newTestTelegramContext(500, 7, 100, "")
			c.chat.Type = telebot.ChatPrivate

			if err := bc.confirmCronCreation(c, job.ID, "100", true, false, "", time.UTC); err != nil {
				t.Fatal(err)
			}
			if len(act.confirmCalls) != 0 {
				t.Fatalf("ineligible job was confirmed: %v", act.confirmCalls)
			}
			if len(act.beginCalls) != 0 && !tc.wantBegin {
				t.Fatalf("ineligible job must not allocate a token: begin=%v", act.beginCalls)
			}
			if len(act.beginCalls) == 0 && tc.wantBegin {
				t.Fatalf("effective-profile check needs Begin: begin=%v", act.beginCalls)
			}
			if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "aguardando ativação") {
				t.Fatalf("pending confirmation = %#v", c.sentTexts)
			}
			if !strings.Contains(c.sentTexts[0], "Perfil: "+tc.profile) {
				t.Fatalf("pending message lacks permission summary: %q", c.sentTexts[0])
			}
			markup := cronMarkupButtonData(firstCronMarkup(c.sentOpts[0]))
			if !strings.Contains(strings.Join(markup, "|"), "Ativar=activate|"+cronMenuToken(job.ID)+"|bbbbbbbbbbbbbbbb") {
				t.Fatalf("pending confirmation lacks Ativar with digest: %v", markup)
			}
		})
	}
}

func TestConfirmCronCreation_NeedsActivationAndNotDirectStayPending(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-pending")
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "cccccccccccccccc", "tok3", "execute_safe")}
	bc := testActivationController(svc, act)

	// NeedsActivation: the extraction may be incomplete — Begin is never run.
	c1 := newTestTelegramContext(500, 7, 100, "")
	c1.chat.Type = telebot.ChatPrivate
	if err := bc.confirmCronCreation(c1, job.ID, "100", true, true, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(act.beginCalls) != 0 || len(act.confirmCalls) != 0 {
		t.Fatalf("NeedsActivation must not auto-approve: begin=%v confirm=%v", act.beginCalls, act.confirmCalls)
	}
	if !strings.Contains(c1.sentTexts[0], "aguardando ativação") {
		t.Fatalf("NeedsActivation reply = %q", c1.sentTexts[0])
	}

	// Not direct (forwarded, caption, document-derived): stays pending.
	act2 := &fakeCronActivation{review: activationTestReview(job, "cccccccccccccccc", "tok3", "execute_safe")}
	bc2 := testActivationController(svc, act2)
	c2 := newTestTelegramContext(500, 7, 100, "")
	c2.chat.Type = telebot.ChatPrivate
	if err := bc2.confirmCronCreation(c2, job.ID, "100", false, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(act2.beginCalls) != 0 || len(act2.confirmCalls) != 0 {
		t.Fatalf("non-direct must not auto-approve: begin=%v confirm=%v", act2.beginCalls, act2.confirmCalls)
	}
}

func TestConfirmCronCreation_BeginAndConfirmErrorsStayPending(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-err")
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}

	beginErr := &fakeCronActivation{beginErr: errors.New("begin failed")}
	bc1 := testActivationController(svc, beginErr)
	c1 := newTestTelegramContext(500, 7, 100, "")
	c1.chat.Type = telebot.ChatPrivate
	if err := bc1.confirmCronCreation(c1, job.ID, "100", true, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(c1.sentTexts) != 1 || !strings.Contains(c1.sentTexts[0], "aguardando ativação") {
		t.Fatalf("Begin error must stay pending: %#v", c1.sentTexts)
	}

	confirmErr := &fakeCronActivation{
		review:     activationTestReview(job, "dddddddddddddddd", "tok4", "execute_safe"),
		confirmErr: errors.New("confirm failed"),
	}
	bc2 := testActivationController(svc, confirmErr)
	c2 := newTestTelegramContext(500, 7, 100, "")
	c2.chat.Type = telebot.ChatPrivate
	if err := bc2.confirmCronCreation(c2, job.ID, "100", true, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(c2.sentTexts) != 1 || !strings.Contains(c2.sentTexts[0], "aguardando ativação") || strings.Contains(c2.sentTexts[0], "ativo.") {
		t.Fatalf("Confirm error must never report active: %#v", c2.sentTexts)
	}
}

func TestConfirmCronCreation_GroupIncludesWithheldFieldsNote(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-group-note")
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok-g", "execute_safe")}
	bc := testActivationController(svc, act)

	group := newTestTelegramContext(500, 7, 100, "")
	group.chat.Type = telebot.ChatSuperGroup
	if err := bc.confirmCronCreation(group, job.ID, "100", false, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(group.sentTexts[0], cronGroupWithheldFields) {
		t.Fatalf("group creation reply must state withheld fields: %q", group.sentTexts[0])
	}

	private := newTestTelegramContext(500, 7, 100, "")
	private.chat.Type = telebot.ChatPrivate
	act2 := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok-g", "execute_safe")}
	bc2 := testActivationController(svc, act2)
	if err := bc2.confirmCronCreation(private, job.ID, "100", false, false, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(private.sentTexts[0], cronGroupWithheldFields) {
		t.Fatalf("private creation reply must not carry the group note: %q", private.sentTexts[0])
	}
}

func TestRefreshCronActivation_GroupIncludesWithheldFieldsNote(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-refresh-note")
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: activationTestReview(job, "cdcdcdcdcdcdcdcd", "tok-r", "execute_safe")}
	bc := testActivationController(svc, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatSuperGroup

	if err := bc.refreshCronActivation(c, job, act.review); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, cronGroupWithheldFields) {
		t.Fatalf("refreshed group card must state withheld fields: %q", c.editedText)
	}
}

// flipApprovalService simulates a confirmation that lands in the store
// despite the client seeing an error: the first read returns the job
// pending, every later read returns it approved.
type flipApprovalService struct {
	*fakeCronCommandService
	calls int
	job   cron.CronJob
}

func (s *flipApprovalService) ListJobsByOwner(ctx context.Context, owner string) ([]cron.CronJob, error) {
	s.calls++
	job := s.job
	if s.calls > 1 {
		job.ApprovalRecorded = true
	}
	return []cron.CronJob{job}, nil
}
