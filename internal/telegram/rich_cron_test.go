package telegram

import (
	"context"
	"net/http"
	"path"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
)

// B: cron success results may go rich; failures, notices and cards never do.
const cronHeaderFixture = "📋 Resultado agendamento (abcd1234):\n\n"

func cronJobFixture() cron.CronJob {
	return cron.CronJob{ID: "abcd1234-0000-0000-0000-000000000000", TargetChatID: 1, TargetThreadID: 7}
}

func cronDeliveryFor(bot *telebot.Bot, rich bool) *cron.TelegramDelivery {
	bc := &BotController{bot: bot, config: &config.AppConfig{RichMessages: rich}}
	return cron.NewTelegramDelivery(bc.ChatSender())
}

func TestCronResultPlainStaysClassic(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	if err := cronDeliveryFor(bot, true).Deliver(context.Background(), cronJobFixture(), &cron.ExecutionResult{Output: "oi **mundo**"}, nil); err != nil {
		t.Fatal(err)
	}
	methods, bodies := api.calls()
	if len(methods) != 1 || methods[0] != "sendMessage" {
		t.Fatalf("plain result must stay classic: %v", methods)
	}
	if bodies[0]["text"] != cronHeaderFixture+"oi <b>mundo</b>" {
		t.Fatalf("classic text changed: %q", bodies[0]["text"])
	}
}

func TestCronResultTableIsOneRichMessageWithThread(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	if err := cronDeliveryFor(bot, true).Deliver(context.Background(), cronJobFixture(), &cron.ExecutionResult{Output: richFixtureTable}, nil); err != nil {
		t.Fatal(err)
	}
	methods, bodies := api.calls()
	if len(methods) != 1 || methods[0] != "sendRichMessage" {
		t.Fatalf("table result must be one rich message: %v", methods)
	}
	if bodies[0]["message_thread_id"] != float64(7) || bodies[0]["chat_id"] != float64(1) {
		t.Fatalf("thread or chat missing: %v", bodies[0])
	}
}

func TestCronFailureStaysClassicWithFlagOn(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	execErr := errText2("| a | b |\n|--|--|\n| 1 | 2 |")
	if err := cronDeliveryFor(bot, true).Deliver(context.Background(), cronJobFixture(), nil, execErr); err != nil {
		t.Fatal(err)
	}
	if methods, _ := api.calls(); len(methods) != 1 || methods[0] != "sendMessage" {
		t.Fatalf("failure must stay classic even with table-like text: %v", methods)
	}
}

type errText2 string

func (e errText2) Error() string { return string(e) }

func TestCronUncertainRichIsNotRepeated(t *testing.T) {
	bot, api := newFakeAPIBot(t, func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) != "sendRichMessage" {
			replyOK(w, r)
			return
		}
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	})
	if err := cronDeliveryFor(bot, true).Deliver(context.Background(), cronJobFixture(), &cron.ExecutionResult{Output: richFixtureTable}, nil); err == nil {
		t.Fatal("uncertain rich delivery must return an error")
	}
	if methods, _ := api.calls(); len(methods) != 1 || methods[0] != "sendRichMessage" {
		t.Fatalf("uncertain rich result was repeated: %v", methods)
	}
}

func TestCronRefusalFallsBackOnce(t *testing.T) {
	bot, api := newFakeAPIBot(t, func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) == "sendRichMessage" {
			replyError(400, "Bad Request: refused")(w, r)
			return
		}
		replyOK(w, r)
	})
	if err := cronDeliveryFor(bot, true).Deliver(context.Background(), cronJobFixture(), &cron.ExecutionResult{Output: richFixtureTable}, nil); err != nil {
		t.Fatal(err)
	}
	if methods, _ := api.calls(); len(methods) != 2 || methods[0] != "sendRichMessage" || methods[1] != "sendMessage" {
		t.Fatalf("refusal must fall back exactly once: %v", methods)
	}
}

func TestCronFlagOffIsTodaysRequest(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	if err := cronDeliveryFor(bot, false).Deliver(context.Background(), cronJobFixture(), &cron.ExecutionResult{Output: richFixtureTable}, nil); err != nil {
		t.Fatal(err)
	}
	_, got := api.calls()
	bot2, api2 := newFakeAPIBot(t, replyOK)
	if err := SendTextWithThread(bot2, &telebot.Chat{ID: 1}, cronHeaderFixture+richFixtureTable, 7); err != nil {
		t.Fatal(err)
	}
	_, want := api2.calls()
	if len(got) != 1 || len(want) != 1 || got[0]["text"] != want[0]["text"] || got[0]["parse_mode"] != want[0]["parse_mode"] {
		t.Fatalf("flag off changed the request: got %v want %v", got, want)
	}
}
