package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
)

type fakeAPI struct {
	mu      sync.Mutex
	methods []string
	bodies  []map[string]any
}

func (f *fakeAPI) record(r *http.Request, body []byte) {
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.methods = append(f.methods, path.Base(r.URL.Path))
	f.bodies = append(f.bodies, parsed)
}

func (f *fakeAPI) calls() ([]string, []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...), append([]map[string]any(nil), f.bodies...)
}

// newFakeAPIBot serves the Bot API from httptest; handle writes each reply.
func newFakeAPIBot(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) (*telebot.Bot, *fakeAPI) {
	t.Helper()
	api := &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		api.record(r, body)
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	bot, err := telebot.NewBot(telebot.Settings{URL: srv.URL, Offline: true})
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	return bot, api
}

func replyOK(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42,"date":1,"chat":{"id":1,"type":"private"}}}`))
}

func replyError(code int, description string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":` + strconv.Itoa(code) + `,"description":"` + description + `"}`))
	}
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestSendRichMessagePayloadCarriesThreadAndHTMLOnly(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	id, err := sendRichMessage(bot, 1001, 7, "<b>oi</b>")
	if err != nil {
		t.Fatal(err)
	}
	if id != 42 {
		t.Errorf("message id = %d, want 42", id)
	}
	methods, bodies := api.calls()
	if len(methods) != 1 || methods[0] != "sendRichMessage" {
		t.Fatalf("methods = %v", methods)
	}
	body := bodies[0]
	if body["message_thread_id"] != float64(7) || body["chat_id"] != float64(1001) {
		t.Errorf("thread or chat missing: %v", body)
	}
	rich, _ := body["rich_message"].(map[string]any)
	if rich["html"] != "<b>oi</b>" || rich["skip_entity_detection"] != true {
		t.Errorf("rich_message = %v", rich)
	}
	for _, forbidden := range []string{"markdown", "blocks"} {
		if _, ok := rich[forbidden]; ok {
			t.Errorf("rich_message carries %q", forbidden)
		}
	}
}

func TestRichRefusalFallsBackOnceWithReason(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyError(400, "Bad Request: rich message rejected"))
	logs := captureLog(t)
	res, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1}, richFixtureTable /* was "**x**" */)
	if err != nil || handled {
		t.Fatalf("refusal must fall back cleanly: handled=%v err=%v", handled, err)
	}
	methods, _ := api.calls()
	if len(methods) != 1 {
		t.Errorf("rich requests = %d, want 1", len(methods))
	}
	if !strings.Contains(logs.String(), "rich message rejected") {
		t.Errorf("reason not logged: %q", logs.String())
	}
	if res.State != "" {
		t.Errorf("a refusal must not report a delivery state: %+v", res)
	}
}

func TestRichMethodMissingFallsBack(t *testing.T) {
	bot, _ := newFakeAPIBot(t, replyError(404, "Not Found"))
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1}, richFixtureTable)
	if err != nil || handled {
		t.Fatalf("404 must fall back: handled=%v err=%v", handled, err)
	}
}

func TestRichFloodFallsBackToClassic(t *testing.T) {
	bot, _ := newFakeAPIBot(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 1","parameters":{"retry_after":1}}`))
	})
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1}, richFixtureTable)
	if err != nil || handled {
		t.Fatalf("429 was not sent, so it falls back: handled=%v err=%v", handled, err)
	}
}

func TestRichDroppedConnectionIsUncertainAndNotResent(t *testing.T) {
	bot, api := newFakeAPIBot(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1}, richFixtureTable)
	if err == nil || !handled {
		t.Fatalf("dropped connection must be an uncertain delivery: handled=%v err=%v", handled, err)
	}
	methods, _ := api.calls()
	if len(methods) != 1 {
		t.Errorf("uncertain delivery resent: %d requests", len(methods))
	}
}

func TestRichUnreadableResponseIsUncertain(t *testing.T) {
	bot, api := newFakeAPIBot(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json"))
	})
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1}, richFixtureTable)
	if err == nil || !handled {
		t.Fatalf("unreadable success must be uncertain: handled=%v err=%v", handled, err)
	}
	methods, _ := api.calls()
	if len(methods) != 1 {
		t.Errorf("unreadable response resent: %d requests", len(methods))
	}
}

func TestRichFlagOffSendsTodaysClassicRequest(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	bc := &BotController{bot: bot, config: &config.AppConfig{RichMessages: false}}
	out := telegramPipelineOutput{bc: bc, tg: NewTelegramTransport(bot)}
	_, err := out.SendReplyWithContext(context.Background(), pipelinepkg.DeliveryRequest{ChatID: 1, ThreadID: 7, Text: "**oi**"})
	if err != nil {
		t.Fatal(err)
	}
	methods, bodies := api.calls()
	if len(methods) != 1 || methods[0] != "sendMessage" {
		t.Fatalf("flag off must send sendMessage only: %v", methods)
	}
	if bodies[0]["parse_mode"] != "HTML" || bodies[0]["text"] != "<b>oi</b>" {
		t.Errorf("classic request changed: %v", bodies[0])
	}
}

func TestRichFlagOnSendsOneRichMessage(t *testing.T) {
	bot, api := newFakeAPIBot(t, replyOK)
	bc := &BotController{bot: bot, config: &config.AppConfig{RichMessages: true}}
	out := telegramPipelineOutput{bc: bc, tg: NewTelegramTransport(bot)}
	_, err := out.SendReplyWithContext(context.Background(), pipelinepkg.DeliveryRequest{ChatID: 1, ThreadID: 7, Text: "| a | b |\n|--|--|\n| 1 | 2 |"})
	if err != nil {
		t.Fatal(err)
	}
	methods, _ := api.calls()
	if len(methods) != 1 || methods[0] != "sendRichMessage" {
		t.Fatalf("flag on must send one rich message: %v", methods)
	}
}
