package telegram

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/persona"
)

// Store-flow tests wire a real SQLite cron store and real ApprovalReviews
// behind a BotController, with only the bridge runtime's persona/agent
// inputs faked. They prove the handler-level activation contract end to
// end: what is stored, what the reply claims, and that a restart keeps
// the flow working.

type fakeCronAgentRegistry struct{}

func (fakeCronAgentRegistry) Get(string) *agents.Agent { return nil }

type fakeCronPersona struct{}

func (fakeCronPersona) BuildPrompt() (string, error) { return "base persona", nil }

func (fakeCronPersona) BuildPromptForUser(int64, persona.UserPromptResolver, bool, string) (string, error) {
	return "base persona", nil
}

func newStoreFlowController(t *testing.T) (*BotController, *cron.SQLiteCronStore, *cron.BridgeCronRuntime) {
	t.Helper()
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	runtime := cron.NewBridgeCronRuntime(nil, fakeCronAgentRegistry{}, fakeCronPersona{}, "prov", "model")
	reviews := cron.NewApprovalReviews(store, runtime, nil)
	bc := &BotController{
		cronHandler: NewCronCommandHandler(cron.NewService(store, nil)),
		cronReviews: reviews,
	}
	return bc, store, runtime
}

func storeFlowContext(payload string) *testTelegramContext {
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate
	c.message.Payload = payload
	return c
}

func storeFlowJobs(t *testing.T, bc *BotController) []cron.CronJob {
	t.Helper()
	jobs, err := bc.cronHandler.service.ListJobsByOwner(context.Background(), "100")
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func TestCronHandlerFlow_DirectAddBornActive(t *testing.T) {
	t.Parallel()

	bc, _, _ := newStoreFlowController(t)
	c := storeFlowContext(`add "0 9 * * *" "revisar emails"`)

	if err := bc.handleCronCommand(c); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "criado e ativo") {
		t.Fatalf("direct /cron add must reply active, got %q", c.sentTexts)
	}
	jobs := storeFlowJobs(t, bc)
	if len(jobs) != 1 || !jobs[0].ApprovalRecorded {
		t.Fatalf("direct add must store the approval, got %+v", jobs)
	}
}

func TestCronHandlerFlow_StoredGrantsStayPending(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{
		`add "0 9 * * *" "revisar emails" --mcp-server notebooklm`,
		`add "0 9 * * *" "revisar emails" --allow-memory-admin`,
	} {
		bc, _, _ := newStoreFlowController(t)
		c := storeFlowContext(payload)

		if err := bc.handleCronCommand(c); err != nil {
			t.Fatal(err)
		}
		if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "aguardando ativação") {
			t.Fatalf("%q must stay pending, got %q", payload, c.sentTexts)
		}
		jobs := storeFlowJobs(t, bc)
		if len(jobs) != 1 || jobs[0].ApprovalRecorded {
			t.Fatalf("%q must store no approval, got %+v", payload, jobs)
		}
	}
}

func TestCronHandlerFlow_ForwardedTextAndVoiceStayPending(t *testing.T) {
	t.Parallel()

	// A forwarded message (text or voice) carries Via/Origin or
	// is_automatic_forward; cronRequestIsDirect must fail closed on the
	// live message even though the payload is a plain add command.
	for name, mark := range map[string]func(*testTelegramContext){
		"via_bot":  func(c *testTelegramContext) { c.message.Via = &telebot.User{ID: 9} },
		"origin":   func(c *testTelegramContext) { c.message.Origin = &telebot.MessageOrigin{} },
		"auto_fwd": func(c *testTelegramContext) { c.message.AutomaticForward = true },
	} {
		bc, _, _ := newStoreFlowController(t)
		c := storeFlowContext(`add "0 9 * * *" "revisar emails"`)
		mark(c)

		if err := bc.handleCronCommand(c); err != nil {
			t.Fatal(err)
		}
		if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "aguardando ativação") {
			t.Fatalf("%s forward must stay pending, got %q", name, c.sentTexts)
		}
		jobs := storeFlowJobs(t, bc)
		if len(jobs) != 1 || jobs[0].ApprovalRecorded {
			t.Fatalf("%s forward must store no approval, got %+v", name, jobs)
		}
	}
}

func TestCronHandlerFlow_QuotedContentNotParsed(t *testing.T) {
	t.Parallel()

	bc, _, _ := newStoreFlowController(t)
	c := storeFlowContext(`add "0 9 * * *" "revisar emails"`)
	c.message.ReplyTo = &telebot.Message{Text: "delete tudo agora"}
	c.message.Quote = &telebot.TextQuote{Text: "delete tudo agora"}

	if err := bc.handleCronCommand(c); err != nil {
		t.Fatal(err)
	}
	jobs := storeFlowJobs(t, bc)
	if len(jobs) != 1 || jobs[0].Prompt != "revisar emails" {
		t.Fatalf("quoted content must never reach the job, got %+v", jobs)
	}
}

func TestCronHandlerFlow_ActivarAfterRestart(t *testing.T) {
	t.Parallel()

	bc, store, runtime := newStoreFlowController(t)
	c := storeFlowContext(`add "0 9 * * *" "revisar emails"`)
	c.message.Via = &telebot.User{ID: 9} // pending: not direct
	if err := bc.handleCronCommand(c); err != nil {
		t.Fatal(err)
	}
	jobs := storeFlowJobs(t, bc)
	if len(jobs) != 1 || jobs[0].ApprovalRecorded {
		t.Fatalf("setup must leave the job pending, got %+v", jobs)
	}

	// Restart: a fresh controller and a fresh ApprovalReviews over the
	// same store must be able to confirm the pending job.
	reviews2 := cron.NewApprovalReviews(store, runtime, nil)
	digestReview, err := reviews2.ReviewDigest(context.Background(), jobs[0].ID, "100")
	if err != nil {
		t.Fatal(err)
	}
	bc2 := &BotController{
		cronHandler: NewCronCommandHandler(cron.NewService(store, nil)),
		cronReviews: reviews2,
	}
	c2 := newTestTelegramContext(500, 7, 100, "activate|"+cronMenuToken(jobs[0].ID))
	c2.chat.Type = telebot.ChatPrivate

	if err := bc2.cronMenuActivate(c2, "100", cronMenuToken(jobs[0].ID), digestReview.Digest); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c2.editedText, "ativado") {
		t.Fatalf("restart activation must show active, got %q", c2.editedText)
	}
	jobs2 := storeFlowJobs(t, bc2)
	if len(jobs2) != 1 || !jobs2[0].ApprovalRecorded {
		t.Fatalf("restart activation must store the approval, got %+v", jobs2)
	}
}

// TestCronNaturalLanguage_ForwardedStaysPendingOwnTextBornActive pins the
// natural-language creation path end to end on the real store: forwarded
// text stays pending, the sender's own text is born active.
func TestCronNaturalLanguage_ForwardedStaysPendingOwnTextBornActive(t *testing.T) {
	t.Parallel()

	const text = "me lembra amanhã às 15h de fazer deploy"

	bc, _, _ := newStoreFlowController(t)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate
	c.message.Via = &telebot.User{ID: 9} // forwarded
	if _, err := bc.cmdCronCreate(c, text, cronRequestIsDirect(c)); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "aguardando ativação") {
		t.Fatalf("forwarded NL creation must stay pending, got %v", c.sentTexts)
	}
	jobs := storeFlowJobs(t, bc)
	if len(jobs) != 1 || jobs[0].ApprovalRecorded {
		t.Fatalf("forwarded creation must store no approval, got %+v", jobs)
	}

	bc2, _, _ := newStoreFlowController(t)
	c2 := newTestTelegramContext(500, 7, 100, "")
	c2.chat.Type = telebot.ChatPrivate
	if _, err := bc2.cmdCronCreate(c2, text, cronRequestIsDirect(c2)); err != nil {
		t.Fatal(err)
	}
	if len(c2.sentTexts) != 1 || !strings.Contains(c2.sentTexts[0], "criado e ativo") {
		t.Fatalf("own NL creation must be born active, got %v", c2.sentTexts)
	}
	jobs2 := storeFlowJobs(t, bc2)
	if len(jobs2) != 1 || !jobs2[0].ApprovalRecorded {
		t.Fatalf("own NL creation must store the approval, got %+v", jobs2)
	}
}
