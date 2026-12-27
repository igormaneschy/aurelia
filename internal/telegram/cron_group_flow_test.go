package telegram

import (
	"context"
	"strings"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// Group flow tests drive the real store and the real handlers so the
// same-thread and thread-0 contracts hold on the paths users take: the
// "meus agendamentos" listing, a natural-language creation and the Ativar tap.

const testGroupChatID int64 = -1001234

func newGroupFlowController(t *testing.T) *BotController {
	t.Helper()
	bc, _, _ := newStoreFlowController(t)
	bc.allowedUsers = map[int64]struct{}{100: {}}
	bc.bot = newOfflineTestBot(t)
	return bc
}

// createPendingJob creates a job through the /cron add handler in the given
// chat and thread. A forwarded message keeps the job pending.
func createPendingJob(t *testing.T, bc *BotController, c *testTelegramContext) cron.CronJob {
	t.Helper()
	c.message.Payload = `add "0 9 * * *" "revisar emails"`
	c.message.Via = &telebot.User{ID: 9}
	if err := bc.handleCronCommand(c); err != nil {
		t.Fatal(err)
	}
	jobs := storeFlowJobs(t, bc)
	if len(jobs) != 1 || jobs[0].ApprovalRecorded {
		t.Fatalf("setup must leave one pending job, got %+v", jobs)
	}
	if jobs[0].TargetChatID != c.chat.ID || jobs[0].TargetThreadID != c.message.ThreadID {
		t.Fatalf("job must target chat %d thread %d, got chat %d thread %d",
			c.chat.ID, c.message.ThreadID, jobs[0].TargetChatID, jobs[0].TargetThreadID)
	}
	return jobs[0]
}

// assertMenuListsJob checks that exactly one menu was sent and that it
// carries the job's action buttons; the listing text shows only the header.
func assertMenuListsJob(t *testing.T, c *testTelegramContext, job cron.CronJob) {
	t.Helper()
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "Jobs cron") {
		t.Fatalf("expected exactly one job listing, got %v", c.sentTexts)
	}
	buttons := strings.Join(cronMarkupButtonData(firstCronMarkup(c.sentOpts[0])), "|")
	if !strings.Contains(buttons, cronMenuToken(job.ID)) {
		t.Fatalf("listing must carry the job's action buttons, got %q", buttons)
	}
}

// tapActivar runs the Ativar tap for job with the digest the card shows.
func tapActivar(t *testing.T, bc *BotController, c *testTelegramContext, job cron.CronJob) {
	t.Helper()
	review, err := bc.cronReviews.ReviewDigest(context.Background(), job.ID, "100")
	if err != nil {
		t.Fatal(err)
	}
	if err := bc.cronMenuActivate(c, "100", cronMenuToken(job.ID), review.Digest); err != nil {
		t.Fatal(err)
	}
}

func TestHandleCommand_MeusAgendamentosSendsOneMenu(t *testing.T) {
	t.Parallel()

	bc := newGroupFlowController(t)
	setup := newTestTelegramContext(500, 0, 100, "")
	setup.chat.Type = telebot.ChatPrivate
	job := createPendingJob(t, bc, setup)

	c := newTestTelegramContext(500, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	c.message.Text = "meus agendamentos"
	if err := bc.handleCommand(c, MatchCommand(c.message.Text)); err != nil {
		t.Fatal(err)
	}
	assertMenuListsJob(t, c, job)
}

func TestHandleCommand_NaturalLanguageCreateSendsOneConfirmation(t *testing.T) {
	t.Parallel()

	const text = "me lembra amanhã às 15h de fazer deploy"
	cmd := MatchCommand(text)
	if cmd == nil || cmd.Type != CmdCronCreate {
		t.Fatalf("setup: text must match natural-language creation, got %+v", cmd)
	}
	bc := newGroupFlowController(t)
	c := newTestTelegramContext(500, 0, 100, "")
	c.chat.Type = telebot.ChatPrivate
	c.message.Text = text
	if err := bc.handleCommand(c, cmd); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "criado e ativo") {
		t.Fatalf("natural-language creation must send exactly one confirmation, got %v", c.sentTexts)
	}
}

func TestCronGroupActivate_SameThreadActivates(t *testing.T) {
	t.Parallel()

	bc := newGroupFlowController(t)
	c := newTestTelegramContext(testGroupChatID, 7, 100, "")
	c.chat.Type = telebot.ChatSuperGroup
	job := createPendingJob(t, bc, c)

	tapActivar(t, bc, c, job)
	if !strings.Contains(c.editedText, "ativado") {
		t.Fatalf("group Ativar in the originating thread must activate, got %q", c.editedText)
	}
	if jobs := storeFlowJobs(t, bc); len(jobs) != 1 || !jobs[0].ApprovalRecorded {
		t.Fatalf("group activation must store the approval, got %+v", jobs)
	}
}

func TestCronGroupThreadZero_ListAndActivate(t *testing.T) {
	t.Parallel()

	bc := newGroupFlowController(t)
	c := newTestTelegramContext(testGroupChatID, 0, 100, "")
	c.chat.Type = telebot.ChatSuperGroup
	job := createPendingJob(t, bc, c)

	list := newTestTelegramContext(testGroupChatID, 0, 100, "")
	list.chat.Type = telebot.ChatSuperGroup
	list.message.Text = "meus agendamentos"
	if err := bc.handleCommand(list, MatchCommand(list.message.Text)); err != nil {
		t.Fatal(err)
	}
	assertMenuListsJob(t, list, job)

	tapActivar(t, bc, c, job)
	if !strings.Contains(c.editedText, "ativado") {
		t.Fatalf("group thread 0 Ativar must activate, got %q", c.editedText)
	}
}
