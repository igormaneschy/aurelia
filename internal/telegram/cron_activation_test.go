package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/cron"
)

// fakeCronActivation is the test seam for cronActivationService: it records
// calls and returns configured reviews/errors.
type fakeCronActivation struct {
	review     *cron.ApprovalReview
	beginErr   error
	confirmErr error
	reviewErr  error

	beginCalls   []string
	confirmCalls []string
	reviewCalls  []string
}

func (f *fakeCronActivation) Begin(ctx context.Context, jobID, owner string) (*cron.ApprovalReview, error) {
	f.beginCalls = append(f.beginCalls, jobID)
	if f.beginErr != nil {
		return nil, f.beginErr
	}
	if f.review == nil {
		return nil, errors.New("no review configured")
	}
	return f.review, nil
}

func (f *fakeCronActivation) Confirm(ctx context.Context, token, owner string) error {
	f.confirmCalls = append(f.confirmCalls, token)
	return f.confirmErr
}

func (f *fakeCronActivation) ReviewDigest(ctx context.Context, jobID, owner string) (*cron.ApprovalReview, error) {
	f.reviewCalls = append(f.reviewCalls, jobID)
	if f.reviewErr != nil {
		return nil, f.reviewErr
	}
	if f.review == nil {
		return nil, errors.New("no digest configured")
	}
	return f.review, nil
}

// ownerScopedCronService filters the shared fake's jobs by owner so
// owner-scoping tests exercise the real resolution path.
type ownerScopedCronService struct {
	*fakeCronCommandService
}

func (s ownerScopedCronService) ListJobsByOwner(ctx context.Context, owner string) ([]cron.CronJob, error) {
	jobs, err := s.fakeCronCommandService.ListJobsByOwner(ctx, owner)
	var out []cron.CronJob
	for _, j := range jobs {
		if j.OwnerUserID == owner {
			out = append(out, j)
		}
	}
	return out, err
}

func testActivationController(service *fakeCronCommandService, act *fakeCronActivation) *BotController {
	bc := testCronMenuController(service)
	bc.cronActivation = act
	return bc
}

func activationTestJob(id string) cron.CronJob {
	next := time.Now().Add(time.Hour).UTC()
	return cron.CronJob{
		ID: id, OwnerUserID: "100", TargetChatID: 500, TargetThreadID: 7,
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "revisar emails",
		NextRunAt: &next, Active: false,
	}
}

func activationTestReview(job cron.CronJob, digest, token, profile string) *cron.ApprovalReview {
	return &cron.ApprovalReview{
		Token: token, Digest: digest, Job: job,
		AllowedTools: []string{"Read", "Grep"},
		Security:     bridge.SecurityContext{Profile: profile, Cwd: "/Users/igor/projetos/aurelia"},
	}
}

func firstCronSendOptions(opts []interface{}) *telebot.SendOptions {
	for _, opt := range opts {
		if so, ok := opt.(*telebot.SendOptions); ok {
			return so
		}
	}
	return nil
}

func cronMarkupButtonData(menu *telebot.ReplyMarkup) []string {
	var out []string
	if menu == nil {
		return out
	}
	for _, row := range menu.InlineKeyboard {
		for _, b := range row {
			out = append(out, b.Text+"="+b.Data)
		}
	}
	return out
}

func TestCronRequestIsDirect(t *testing.T) {
	t.Parallel()

	own := newTestTelegramContext(1, 0, 100, "")
	if !cronRequestIsDirect(own) {
		t.Error("own text must be direct")
	}

	reply := newTestTelegramContext(1, 0, 100, "")
	reply.message.ReplyTo = &telebot.Message{ID: 1}
	if !cronRequestIsDirect(reply) {
		t.Error("replying to a message must not disqualify own text")
	}

	voice := newTestTelegramContext(1, 0, 100, "")
	voice.message.Voice = &telebot.Voice{FileID: "v"}
	if !cronRequestIsDirect(voice) {
		t.Error("own voice must be direct")
	}

	fwdText := newTestTelegramContext(1, 0, 100, "")
	fwdText.message.OriginalSender = &telebot.User{ID: 5}
	if cronRequestIsDirect(fwdText) {
		t.Error("forwarded text must not be direct")
	}

	fwdVoice := newTestTelegramContext(1, 0, 100, "")
	fwdVoice.message.Voice = &telebot.Voice{FileID: "v"}
	fwdVoice.message.Origin = &telebot.MessageOrigin{}
	if cronRequestIsDirect(fwdVoice) {
		t.Error("forwarded voice must not be direct")
	}

	autoFwd := newTestTelegramContext(1, 0, 100, "")
	autoFwd.message.AutomaticForward = true
	if cronRequestIsDirect(autoFwd) {
		t.Error("automatic forward must not be direct")
	}

	caption := newTestTelegramContext(1, 0, 100, "")
	caption.message.Photo = &telebot.Photo{FileID: "p"}
	if cronRequestIsDirect(caption) {
		t.Error("photo caption text must not be direct")
	}

	nilMsg := newTestTelegramContext(1, 0, 100, "")
	nilMsg.message = nil
	if cronRequestIsDirect(nilMsg) {
		t.Error("missing message must not be direct")
	}
}

// TestCronMenuActivate_Flow covers the Ativar tap end to end: a digest
// match confirms and shows active; a mismatch refreshes the card without
// confirming; Begin and Confirm failures leave the job pending.
func TestCronMenuActivate_Flow(t *testing.T) {
	t.Parallel()

	digest := "dddddddddddddddd"
	token := cronMenuToken("job-act")

	t.Run("Digest match confirms and shows active", func(t *testing.T) {
		t.Parallel()
		job := activationTestJob("job-act")
		svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
		act := &fakeCronActivation{review: activationTestReview(job, digest, "tok-f", "execute_safe")}
		bc := testActivationController(svc, act)
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.cronMenuActivate(c, "100", token, digest); err != nil {
			t.Fatal(err)
		}
		if len(act.beginCalls) != 1 || len(act.confirmCalls) != 1 {
			t.Fatalf("digest match must Begin+Confirm once: begin=%v confirm=%v", act.beginCalls, act.confirmCalls)
		}
		if !strings.Contains(c.editedText, "ativado") {
			t.Fatalf("active rendering = %q", c.editedText)
		}
	})

	t.Run("Digest mismatch refreshes without confirming", func(t *testing.T) {
		t.Parallel()
		job := activationTestJob("job-act")
		svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
		act := &fakeCronActivation{review: activationTestReview(job, digest, "tok-f", "execute_safe")}
		bc := testActivationController(svc, act)
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.cronMenuActivate(c, "100", token, "ffffffffffffffff"); err != nil {
			t.Fatal(err)
		}
		if len(act.confirmCalls) != 0 {
			t.Fatalf("mismatch must not Confirm: %v", act.confirmCalls)
		}
		refreshed := c.editedText
		if len(c.sentTexts) > 0 {
			refreshed = c.sentTexts[len(c.sentTexts)-1]
		}
		if !strings.Contains(refreshed, "mudou") {
			t.Fatalf("mismatch must refresh the card: %q", refreshed)
		}
	})

	t.Run("Begin error stays pending", func(t *testing.T) {
		t.Parallel()
		job := activationTestJob("job-act")
		svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
		act := &fakeCronActivation{beginErr: errors.New("boom")}
		bc := testActivationController(svc, act)
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.cronMenuActivate(c, "100", token, digest); err != nil {
			t.Fatal(err)
		}
		if len(act.confirmCalls) != 0 || !strings.Contains(c.editedText, "continua pendente") {
			t.Fatalf("Begin error handling = %q", c.editedText)
		}
	})

	t.Run("Confirm failure stays pending", func(t *testing.T) {
		t.Parallel()
		job := activationTestJob("job-act")
		svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
		act := &fakeCronActivation{
			review:     activationTestReview(job, digest, "tok-f", "execute_safe"),
			confirmErr: errors.New("stale"),
		}
		bc := testActivationController(svc, act)
		c := newTestTelegramContext(500, 7, 100, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.cronMenuActivate(c, "100", token, digest); err != nil {
			t.Fatal(err)
		}
		if len(act.confirmCalls) != 1 || !strings.Contains(c.editedText, "continua pendente") {
			t.Fatalf("Confirm failure handling = %q", c.editedText)
		}
	})
}

func TestCronMenuActivate_NonOwnerCannotChange(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-owner")
	base := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	svc := ownerScopedCronService{base}
	act := &fakeCronActivation{review: activationTestReview(job, "aaaaaaaaaaaaaaaa", "tok-no", "execute_safe")}
	bc := testActivationController(base, act)
	bc.cronHandler.service = svc
	bc.allowedUsers = map[int64]struct{}{100: {}, 200: {}}
	token := cronMenuToken(job.ID)

	for _, data := range []string{
		"activate|" + token + "|aaaaaaaaaaaaaaaa",
		"pause|" + token,
		"delete|" + token,
		"detail|" + token,
	} {
		c := newTestTelegramContext(500, 7, 200, data)
		c.chat.Type = telebot.ChatSuperGroup
		if err := bc.handleCronMenuCallback(c); err != nil {
			t.Fatal(err)
		}
		if len(act.confirmCalls) != 0 {
			t.Fatalf("non-owner %q changed the job", data)
		}
		if c.editedText != "" {
			t.Fatalf("non-owner %q must not edit the owner's message: %q", data, c.editedText)
		}
		if !strings.Contains(strings.Join(c.callbackResponses, "|"), "Job não encontrado") {
			t.Fatalf("non-owner %q refusal = %q", data, c.callbackResponses)
		}
	}
}

func TestCronActivateCallbackFitsBudget(t *testing.T) {
	t.Parallel()

	data := "\fcron_menu|activate|" + cronMenuToken(strings.Repeat("a", 80)) + "|" + strings.Repeat("b", 16)
	if len(data) > 64 {
		t.Fatalf("callback data has %d bytes, want <= 64: %q", len(data), data)
	}
}

func TestCronRequestIsDirect_FailClosed(t *testing.T) {
	t.Parallel()

	nilSender := newTestTelegramContext(1, 0, 100, "")
	nilSender.sender = nil
	if cronRequestIsDirect(nilSender) {
		t.Error("nil sender must not be direct")
	}

	viaBot := newTestTelegramContext(1, 0, 100, "")
	viaBot.message.Via = &telebot.User{ID: 9}
	if cronRequestIsDirect(viaBot) {
		t.Error("via_bot message must not be direct")
	}

	senderChat := newTestTelegramContext(1, 0, 100, "")
	senderChat.message.SenderChat = &telebot.Chat{ID: 9}
	if cronRequestIsDirect(senderChat) {
		t.Error("sender_chat message must not be direct")
	}

	doc := newTestTelegramContext(1, 0, 100, "")
	doc.message.Document = &telebot.Document{FileID: "d"}
	if cronRequestIsDirect(doc) {
		t.Error("document message must not be direct")
	}

	captionOnly := newTestTelegramContext(1, 0, 100, "")
	captionOnly.message.Caption = "agenda todo dia às 9h revisar emails"
	if cronRequestIsDirect(captionOnly) {
		t.Error("caption text must not be direct")
	}
}

func TestCronRequestIsDirectNilContext(t *testing.T) {
	t.Parallel()

	if cronRequestIsDirect(nil) {
		t.Error("nil context must not be direct")
	}
}

func TestCronMenuActivate_ConfirmErrorWithRecordedApprovalShowsActive(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-act")
	base := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	svc := &flipApprovalService{fakeCronCommandService: base, job: job}
	act := &fakeCronActivation{
		review:     activationTestReview(job, "eeeeeeeeeeeeeeee", "tok-f", "execute_safe"),
		confirmErr: errors.New("response lost"),
	}
	bc := testActivationController(base, act)
	bc.cronHandler.service = svc
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), "eeeeeeeeeeeeeeee"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "ativado") || strings.Contains(c.editedText, "continua pendente") {
		t.Fatalf("recorded approval must show active, never pending: %q", c.editedText)
	}
}

func TestCronJobActions_PendingActiveOmitsPausarAndPausedShowsResume(t *testing.T) {
	t.Parallel()

	bc := testCronMenuController(&fakeCronCommandService{})
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	// Pending + active (e.g. after a revocation): managed through Ativar.
	job := activationTestJob("job-pa")
	job.Active = true
	joined := strings.Join(cronMarkupButtonData(bc.cronJobActions(c, job, "deadbeefdeadbeef")), "|")
	if strings.Contains(joined, "Pausar") || strings.Contains(joined, "Retomar") || !strings.Contains(joined, "Ativar") {
		t.Fatalf("pending active buttons = %v", joined)
	}

	// Approved + paused: Retomar, no Pausar.
	paused := activationTestJob("job-pz")
	paused.ApprovalRecorded = true
	joined2 := strings.Join(cronMarkupButtonData(bc.cronJobActions(c, paused, "")), "|")
	if !strings.Contains(joined2, "Retomar") || strings.Contains(joined2, "Pausar") {
		t.Fatalf("paused buttons = %v", joined2)
	}
}

func TestCronMenuTokenAmbiguousRefuses(t *testing.T) {
	t.Parallel()

	// Find two distinct job IDs sharing the 8-hex token (birthday bound:
	// ~2^16 attempts for 4 bytes).
	seen := map[string]string{}
	var dupA, dupB, dupToken string
	for i := 0; i < 500000 && dupToken == ""; i++ {
		id := fmt.Sprintf("job-%d", i)
		tk := cronMenuToken(id)
		if first, ok := seen[tk]; ok {
			dupA, dupB, dupToken = first, id, tk
			break
		}
		seen[tk] = id
	}
	if dupToken == "" {
		t.Skip("no token collision found in 500k attempts")
	}

	next := time.Now().Add(time.Hour).UTC()
	jobs := []cron.CronJob{
		{ID: dupA, OwnerUserID: "100", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "alpha", NextRunAt: &next},
		{ID: dupB, OwnerUserID: "100", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "beta", NextRunAt: &next},
	}
	base := &fakeCronCommandService{jobs: jobs}
	bc := testActivationController(base, &fakeCronActivation{})

	cAmb := newTestTelegramContext(500, 7, 100, "")
	cAmb.chat.Type = telebot.ChatPrivate
	if _, err := bc.resolveCronMenuJob(context.Background(), "100", dupToken, cAmb); !errors.Is(err, errCronMenuTokenAmbiguous) {
		t.Fatalf("ambiguous resolve err = %v, want errCronMenuTokenAmbiguous", err)
	}
	// The tap flow refuses instead of acting on the first match.
	act := bc.cronActivation.(*fakeCronActivation)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate
	if err := bc.cronMenuActivate(c, "100", dupToken, "abcdabcdabcdabcd"); err != nil {
		t.Fatal(err)
	}
	if len(act.beginCalls) != 0 {
		t.Fatalf("ambiguous token must not Begin: %v", act.beginCalls)
	}
}

func TestCronMenuActivate_AlreadyApprovedSkipsBegin(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-approved")
	job.ApprovalRecorded = true
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	bc := testActivationController(&fakeCronCommandService{jobs: []cron.CronJob{job}}, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), "abababababababab"); err != nil {
		t.Fatal(err)
	}
	if len(act.beginCalls) != 0 || len(act.confirmCalls) != 0 {
		t.Fatalf("approved job must not Begin/Confirm: begin=%v confirm=%v", act.beginCalls, act.confirmCalls)
	}
	if !strings.Contains(c.editedText, "já está aprovado") {
		t.Fatalf("approved rendering = %q", c.editedText)
	}
}

func TestCronMenuActivate_ExpiredOneShotRefuses(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-expired")
	job.ScheduleType = "once"
	job.NextRunAt = nil
	past := time.Now().Add(-time.Hour)
	job.RunAt = &past
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	bc := testActivationController(&fakeCronCommandService{jobs: []cron.CronJob{job}}, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), "abababababababab"); err != nil {
		t.Fatal(err)
	}
	if c.editedText != cronExpiredOneShotMessage {
		t.Fatalf("expired one-shot = %q", c.editedText)
	}
	if len(act.beginCalls) != 0 || len(act.confirmCalls) != 0 {
		t.Fatalf("expired one-shot must not Begin/Confirm: begin=%v confirm=%v", act.beginCalls, act.confirmCalls)
	}
}

func TestCronMenuActivate_ConfirmReceivesBeginToken(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-token")
	act := &fakeCronActivation{review: activationTestReview(job, "abababababababab", "tok-exato-123", "execute_safe")}
	bc := testActivationController(&fakeCronCommandService{jobs: []cron.CronJob{job}}, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), "abababababababab"); err != nil {
		t.Fatal(err)
	}
	if len(act.confirmCalls) != 1 || act.confirmCalls[0] != "tok-exato-123" {
		t.Fatalf("Confirm must receive the exact Begin token, got %v", act.confirmCalls)
	}
}

// TestRefreshCronActivation_MarkupCarriesFreshDigest pins the mismatch
// path: the refreshed card's Ativar button carries the fresh digest, so
// the next tap compares against current state.
func TestRefreshCronActivation_MarkupCarriesFreshDigest(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-mismatch")
	review := activationTestReview(job, "dddddddddddddddd", "tok-m", "execute_safe")
	act := &fakeCronActivation{review: review}
	bc := testActivationController(&fakeCronCommandService{jobs: []cron.CronJob{job}}, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate

	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), "ffffffffffffffff"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "mudou") {
		t.Fatalf("mismatch must refresh: %q", c.editedText)
	}
	if len(act.confirmCalls) != 0 {
		t.Fatalf("mismatch must not Confirm: %v", act.confirmCalls)
	}
	var found bool
	for _, opt := range c.editedOpts {
		markup, ok := opt.(*telebot.ReplyMarkup)
		if !ok {
			continue
		}
		for _, d := range cronMarkupButtonData(markup) {
			if strings.Contains(d, "activate|"+cronMenuToken(job.ID)+"|dddddddddddddddd") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("refreshed markup must carry the fresh digest: %v", c.editedOpts)
	}
}
