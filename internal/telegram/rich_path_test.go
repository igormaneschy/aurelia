package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/redact"
)

const (
	richFixtureTable = "| a | b |\n|--|--|\n| 1 | 2 |"
	richFixtureToken = "123456789:AAabcdefghijklmnopqrstuvwxyz0123456"
)

func richPathOutput(bot *telebot.Bot, rich bool) telegramPipelineOutput {
	bc := &BotController{bot: bot, config: &config.AppConfig{RichMessages: rich}}
	return telegramPipelineOutput{bc: bc, tg: NewTelegramTransport(bot)}
}

func richPathRequest(text string) pipelinepkg.DeliveryRequest {
	return pipelinepkg.DeliveryRequest{ChatID: 1, ThreadID: 7, UserID: 9, Text: text}
}

func TestRichPlainReplyKeepsClassicRequest(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	if _, err := richPathOutput(bot, true).SendReplyWithContext(context.Background(), richPathRequest("oi **mundo**")); err != nil {
		t.Fatal(err)
	}
	methods, bodies := api.calls()
	if len(methods) != 1 || methods[0] != "sendMessage" {
		t.Fatalf("plain reply must keep the classic request: %v", methods)
	}
	if bodies[0]["parse_mode"] != "HTML" || bodies[0]["text"] != "oi <b>mundo</b>" {
		t.Errorf("classic request changed: %v", bodies[0])
	}
}

func TestRichTriggersUseOneRichMessage(t *testing.T) {
	triggers := map[string]string{
		"table":   richFixtureTable,
		"heading": "# Título",
		"task":    "- [x] feito",
		"details": "<details>\n<summary>R</summary>\n\nx\n\n</details>",
		"fenced":  "```go\nx\n```",
		"long":    strings.Repeat("palavra ", 600),
	}
	for name, text := range triggers {
		t.Run(name, func(t *testing.T) {
			bot, api := newFakeAPIBot(t, replyOK)
			if _, err := richPathOutput(bot, true).SendReplyWithContext(context.Background(), richPathRequest(text)); err != nil {
				t.Fatal(err)
			}
			if methods, _ := api.calls(); len(methods) != 1 || methods[0] != "sendRichMessage" {
				t.Fatalf("trigger %s must send one rich message: %v", name, methods)
			}
		})
	}
}

func TestRichPayloadIsRedacted(t *testing.T) {
	if redact.BotTokens(richFixtureToken) == richFixtureToken {
		t.Fatal("fixture is not a bot token; the test would pass vacuously")
	}
	bot, api := newFakeAPIBot(t, replyOK)
	text := "| a | b |\n|--|--|\n| " + richFixtureToken + " | 2 |"
	if err := sendRichOrClassic(bot, &telebot.Chat{ID: 1}, text, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	_, bodies := api.calls()
	raw, _ := json.Marshal(bodies)
	if strings.Contains(string(raw), richFixtureToken) {
		t.Fatalf("bot token reached the rich payload: %s", raw)
	}
}

func TestRichCancelledContextSendsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	bot, api := newFakeAPIBot(t, replyOK)
	_, errRich := richPathOutput(bot, true).SendReplyWithContext(ctx, richPathRequest(richFixtureTable))
	_, errClassic := richPathOutput(bot, false).SendReplyWithContext(ctx, richPathRequest(richFixtureTable))
	if methods, _ := api.calls(); len(methods) != 0 {
		t.Fatalf("cancelled reply sent requests: %v", methods)
	}
	if (errRich == nil) != (errClassic == nil) {
		t.Fatalf("cancelled rich reply differs from classic: rich=%v classic=%v", errRich, errClassic)
	}
}

func TestRichUncertainChatReplyStoresPendingAndResendsOnlyOnConfirm(t *testing.T) {
	bot, api := newFakeAPIBot(t, func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) != "sendRichMessage" {
			replyOK(w, r)
			return
		}
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	})
	out := richPathOutput(bot, true)
	res, err := out.SendReplyWithContext(context.Background(), richPathRequest(richFixtureTable))
	if err == nil || !res.Uncertain {
		t.Fatalf("dropped rich request must be uncertain: res=%+v err=%v", res, err)
	}
	if methods, _ := api.calls(); len(methods) != 1 {
		t.Fatalf("uncertain reply resent before confirmation: %v", methods)
	}
	item, _ := out.bc.deliveryStore().get(deliveryScope{ChatID: 1, ThreadID: 7, UserID: 9})
	if item == nil || !item.Uncertain || len(item.Parts) == 0 {
		t.Fatalf("classic parts were not stored as pending: %+v", item)
	}
	if _, err := out.bc.cmdRecoverDelivery(1, 7, 9, "/recuperar"); err != nil {
		t.Fatal(err)
	}
	if methods, _ := api.calls(); len(methods) != 1 {
		t.Fatalf("/recuperar without confirmation sent requests: %v", methods)
	}
	if _, err := out.bc.cmdRecoverDelivery(1, 7, 9, "/recuperar confirmar"); err != nil {
		t.Fatal(err)
	}
	methods, _ := api.calls()
	rich, classic := 0, 0
	for _, m := range methods {
		switch m {
		case "sendRichMessage":
			rich++
		case "sendMessage":
			classic++
		}
	}
	if rich != 1 || classic == 0 {
		t.Fatalf("confirmed resend must use classic parts once: %v", methods)
	}
}
