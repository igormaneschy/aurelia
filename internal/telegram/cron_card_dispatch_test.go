package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/security"
)

// recordingSend is the messageSender seam: it records each card and returns
// scripted errors in order.
type recordingSend struct {
	chats   []int64
	texts   []string
	opts    []*telebot.SendOptions
	markups []*telebot.ReplyMarkup
	errs    []error
}

func (r *recordingSend) Send(to telebot.Recipient, what interface{}, opts ...interface{}) (*telebot.Message, error) {
	var chatID int64
	if chat, ok := to.(*telebot.Chat); ok {
		chatID = chat.ID
	}
	r.chats = append(r.chats, chatID)
	r.texts = append(r.texts, fmt.Sprint(what))
	r.opts = append(r.opts, firstCronSendOptions(opts))
	r.markups = append(r.markups, firstCronMarkup(opts))
	if len(r.errs) > 0 {
		err := r.errs[0]
		r.errs = r.errs[1:]
		return nil, err
	}
	return &telebot.Message{}, nil
}

// pollCardsThrough runs one dispatcher poll with the production sender and
// policy over the real store, with the recording transport in place of Telegram.
func pollCardsThrough(t *testing.T, bc *BotController, store *cron.SQLiteCronStore, rec messageSender) {
	t.Helper()
	d := cron.NewActivationCardDispatcher(cron.CardPorts{
		Store: store, Reviews: bc.activationService(), Sender: cronCardSender{bc: bc, send: rec},
		Policy: cronCardPolicy{bc: bc}, Clock: cronCardClock{},
	})
	if err := d.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func cardTestController(t *testing.T) (*BotController, *cron.SQLiteCronStore, *cron.BridgeCronRuntime) {
	t.Helper()
	bc, store, runtime := newStoreFlowController(t)
	bc.allowedUsers = map[int64]struct{}{100: {}}
	bc.allowedGroups = map[int64]struct{}{-1001: {}}
	return bc, store, runtime
}

func TestCronCardActivation_CLICardActivatesAfterRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, runtime := cardTestController(t)
	job := activationTestJob("card-tg-ativar")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.chats) != 1 || rec.chats[0] != -1001 || rec.opts[0].ThreadID != 9 {
		t.Fatalf("card must land in the job's group thread, got chats=%v", rec.chats)
	}
	review, err := bc.activationService().ReviewDigest(ctx, job.ID, "100")
	if err != nil {
		t.Fatal(err)
	}
	buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|")
	if !strings.Contains(buttons, cronMenuToken(job.ID)) || !strings.Contains(buttons, review.Digest) {
		t.Fatalf("card must carry Ativar with the job token and digest, got %q", buttons)
	}

	// Restart: a fresh controller over the same store activates the card's tap.
	bc2 := &BotController{
		cronHandler:  NewCronCommandHandler(cron.NewService(store, nil)),
		cronReviews:  cron.NewApprovalReviews(store, runtime, nil),
		allowedUsers: bc.allowedUsers,
	}
	c := newTestTelegramContext(-1001, 9, 100, "")
	c.chat.Type = telebot.ChatSuperGroup
	if err := bc2.cronMenuActivate(c, "100", cronMenuToken(job.ID), review.Digest); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "ativado") {
		t.Fatalf("the card's Ativar must activate after restart, got %q", c.editedText)
	}
	if jobs := storeFlowJobs(t, bc2); len(jobs) != 1 || !jobs[0].ApprovalRecorded {
		t.Fatalf("activation must store the approval, got %+v", jobs)
	}
}

func TestCronCardActivation_UnsafeGroupCardHasNoAtivar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, _ := cardTestController(t)
	job := activationTestJob("card-tg-unsafe")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	job.Prompt = "revisar\u200b emails"
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.texts) != 1 || !strings.Contains(rec.texts[0], cronGroupUnsafeTask) {
		t.Fatalf("an unsafe group card must withhold the task, got %v", rec.texts)
	}
	if buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|"); strings.Contains(buttons, "activate") {
		t.Fatalf("an unsafe group card must not offer Ativar, got %q", buttons)
	}
}

// A group task that names a sensitive path is withheld the same way: the
// card shows the withholding note and never the path itself.
func TestCronCardActivation_GroupSensitivePathWithholdsTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, _ := cardTestController(t)
	pattern := security.DefaultConfig().SensitivePathPatterns[0]
	job := activationTestJob("card-tg-path")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	job.Prompt = "ler " + pattern
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.texts) != 1 || !strings.Contains(rec.texts[0], cronGroupUnsafeTask) {
		t.Fatalf("a sensitive-path group card must withhold the task, got %v", rec.texts)
	}
	if strings.Contains(rec.texts[0], pattern) {
		t.Fatal("the sensitive path must not appear in the group card")
	}
	if buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|"); strings.Contains(buttons, "activate") {
		t.Fatalf("a sensitive-path group card must not offer Ativar, got %q", buttons)
	}
}

func TestCronCardActivation_ExpiredOneShotCardHasNoAtivar(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, _ := cardTestController(t)
	job := activationTestJob("card-tg-expired")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	past := time.Now().Add(-time.Hour).UTC()
	job.ScheduleType, job.RunAt, job.NextRunAt = "once", &past, &past
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.texts) != 1 || !strings.Contains(rec.texts[0], "reagende") {
		t.Fatalf("an expired one-shot card must say it must be rescheduled, got %v", rec.texts)
	}
	if buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|"); strings.Contains(buttons, "activate") {
		t.Fatalf("an expired one-shot card must not offer Ativar, got %q", buttons)
	}
}

// A job for the owner's own chat (target 0, the internal case) gets its card in
// private, and the Ativar on that card activates the job there.
func TestCronCardActivation_InternalJobAtivarWorksInPrivate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, _ := cardTestController(t)
	job := activationTestJob("card-tg-internal")
	job.TargetChatID, job.TargetThreadID = 0, 0
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.chats) != 1 || rec.chats[0] != 100 || rec.opts[0].ThreadID != 0 {
		t.Fatalf("an internal job's card must go to the owner's private chat, got chats=%v", rec.chats)
	}
	review, err := bc.activationService().ReviewDigest(ctx, job.ID, "100")
	if err != nil {
		t.Fatal(err)
	}
	if buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|"); !strings.Contains(buttons, review.Digest) {
		t.Fatalf("the private card must carry Ativar, got %q", buttons)
	}
	c := newTestTelegramContext(100, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), review.Digest); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.editedText, "ativado") {
		t.Fatalf("the private Ativar must activate the internal job, got %q", c.editedText)
	}
}

func TestCronCardActivation_PermanentThreadErrorFallsBackOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bc, store, _ := cardTestController(t)
	job := activationTestJob("card-tg-gone")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := &recordingSend{errs: []error{&telebot.Error{Code: 400, Description: "Bad Request: message thread not found"}}}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.chats) != 2 || rec.chats[1] != 100 || rec.opts[1].ThreadID != 0 {
		t.Fatalf("a missing thread must fall back once to the owner's private chat, got chats=%v", rec.chats)
	}
	if !strings.Contains(rec.texts[1], "indisponível ou não autorizado") {
		t.Fatalf("the fallback card must say why it moved, got %q", rec.texts[1])
	}
	if jobs := storeFlowJobs(t, bc); len(jobs) != 1 || jobs[0].TargetChatID != 100 || jobs[0].TargetThreadID != 0 {
		t.Fatalf("the fallback must persist the private destination, got %+v", jobs)
	}
}

// cardTestTelegramAPI returns a real telebot.Bot whose Bot API answers getMe and
// every other call with reply, so errors come from telebot's own decoding.
func cardTestTelegramAPI(t *testing.T, reply string) *telebot.Bot {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"aurelia","username":"aurelia_bot"}}`))
			return
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	bot, err := telebot.NewBot(telebot.Settings{Token: "TEST-TOKEN", URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

// TestCronCardSendErrorsFromRealTelebot: typed API errors from telebot classify
// as destination-gone or transient exactly as listed.
func TestCronCardSendErrorsFromRealTelebot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reply string
		gone        bool
	}{
		{"thread not found", `{"ok":false,"error_code":400,"description":"Bad Request: message thread not found"}`, true},
		{"chat not found", `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, true},
		{"kicked from group", `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked from the group chat"}`, true},
		{"blocked by user", `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, true},
		{"no rights to send", `{"ok":false,"error_code":400,"description":"Bad Request: have no rights to send a message"}`, true},
		{"not a channel member", `{"ok":false,"error_code":403,"description":"Forbidden: bot is not a member of the channel chat"}`, true},
		{"not a supergroup member", `{"ok":false,"error_code":403,"description":"Forbidden: bot is not a member of the supergroup chat"}`, true},
		{"not started by user", `{"ok":false,"error_code":403,"description":"Forbidden: bot can't initiate conversation with a user"}`, true},
		{"flood limit", `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3"}`, false},
		{"server error", `{"ok":false,"error_code":500,"description":"Internal Server Error"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bc, _, _ := cardTestController(t)
			job := activationTestJob("card-classify")
			sender := cronCardSender{bc: bc, send: cardTestTelegramAPI(t, tc.reply), token: "TEST-TOKEN"}
			err := sender.SendCard(context.Background(), cron.CardMessage{Job: job,
				Review: activationTestReview(job, "abababababababab", "tok", "execute_safe"), ChatID: -1001, ThreadID: 9})
			if got := errors.Is(err, cron.ErrCardDestinationGone); got != tc.gone {
				t.Fatalf("gone=%v, want %v (err %T %v)", got, tc.gone, err, err)
			}
		})
	}
}

// TestSanitizeTelegramErrorRemovesTokenAndHost: the token-bearing url.Error is
// unwrapped, context sentinels stay matchable and typed API errors pass through.
func TestSanitizeTelegramErrorRemovesTokenAndHost(t *testing.T) {
	t.Parallel()
	const token = "TEST-TOKEN"
	netErr := &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + token + "/sendMessage", Err: errors.New("connection reset by peer")}
	if got := sanitizeTelegramError(token, netErr).Error(); strings.Contains(got, token) || strings.Contains(got, "api.telegram.org") {
		t.Fatalf("url error leaks: %q", got)
	}
	deadline := &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + token + "/sendMessage", Err: context.DeadlineExceeded}
	if !errors.Is(sanitizeTelegramError(token, deadline), context.DeadlineExceeded) {
		t.Fatal("a deadline must stay matchable after sanitizing")
	}
	apiErr := &telebot.Error{Code: 400, Description: "Bad Request: chat not found"}
	if sanitizeTelegramError(token, apiErr) != error(apiErr) {
		t.Fatal("a typed API error must pass through unchanged")
	}
	plain := errors.New("dial failed for https://api.telegram.org/bot" + token + "/getFile")
	if got := sanitizeTelegramError(token, plain).Error(); strings.Contains(got, token) || strings.Contains(got, "api.telegram.org") {
		t.Fatalf("plain text leaks: %q", got)
	}
}

func TestSendWithContextReturnsWhenTheCallStalls(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	defer close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	err := sendWithContext(ctx, func() error {
		<-block
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, cron.ErrCardDestinationGone) {
		t.Fatalf("a stalled send must end at the deadline as a transient error, got %v", err)
	}
}

// A context that is already done returns before the send starts.
func TestSendWithContextSkipsCallWhenAlreadyDone(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := sendWithContext(ctx, func() error {
		called = true
		return nil
	})
	if called || !errors.Is(err, context.Canceled) {
		t.Fatalf("a done context must not start the send: called=%v err=%v", called, err)
	}
}
