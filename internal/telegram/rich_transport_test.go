package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/config"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
)

// Item 6: the classic path with a dropped connection must not return or log the token.
func TestClassicTransportErrorIsRedacted(t *testing.T) {
	logs := captureLog(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	bot, err := telebot.NewBot(telebot.Settings{Token: richFixtureToken, URL: srv.URL, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	out := telegramPipelineOutput{bc: &BotController{bot: bot, config: &config.AppConfig{}}, tg: NewTelegramTransport(bot)}
	_, sendErr := out.SendReplyWithContext(context.Background(), pipelinepkg.DeliveryRequest{ChatID: 1, ThreadID: 7, UserID: 9, Text: "oi"})
	t.Logf("returned error: %q", errText(sendErr))
	t.Logf("log: %q", logs.String())
	for _, text := range []string{errText(sendErr), logs.String()} {
		if strings.Contains(text, richFixtureToken) || strings.Contains(text, "api.telegram.org") {
			t.Fatalf("classic path leaked the token or host: %q", text)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Item 5: entities are shown as the classic path shows them, escaped once.
func TestRichEntitiesMatchClassicEscaping(t *testing.T) {
	for _, md := range []string{"&copy; &lt; &#39; &amp;", "&lt;b&gt;x&lt;/b&gt;"} {
		doc := richMustRender(t, md)
		want := "<p>" + strings.TrimSpace(MarkdownToHTML(md)) + "</p>"
		if doc.HTML != want {
			t.Fatalf("%q: rich %q, classic-escaped %q", md, doc.HTML, want)
		}
	}
}

// Item 6: transport errors lose the token and the API host, and keep errors.Is.
func TestRichTransportErrorIsRedacted(t *testing.T) {
	logs := captureLog(t)
	transport := &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + richFixtureToken + "/sendRichMessage", Err: io.ErrUnexpectedEOF}
	caller := richRawFunc(func(string, interface{}) ([]byte, error) { return nil, transport })
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: caller, chatID: 1}, richFixtureTable)
	if !handled || err == nil {
		t.Fatalf("transport failure must be uncertain: handled=%v err=%v", handled, err)
	}
	for _, text := range []string{err.Error(), logs.String()} {
		if strings.Contains(text, richFixtureToken) || strings.Contains(text, "api.telegram.org") {
			t.Fatalf("token or host in %q", text)
		}
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("errors.Is lost the cause: %v", err)
	}
}

// Item 7: a panic in Raw is uncertain and is not sent again.
func TestRichPanicInRawIsUncertainNotResent(t *testing.T) {
	calls := 0
	caller := richRawFunc(func(string, interface{}) ([]byte, error) {
		calls++
		panic("boom " + richFixtureToken)
	})
	var handled bool
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic escaped the rich route: %v", r)
			}
		}()
		_, handled, err = sendRichReply(context.Background(), richTarget{caller: caller, chatID: 1}, richFixtureTable)
	}()
	if !handled || err == nil || calls != 1 {
		t.Fatalf("panic must be uncertain after one call: handled=%v err=%v calls=%d", handled, err, calls)
	}
	if strings.Contains(err.Error(), richFixtureToken) {
		t.Fatalf("token in panic error: %v", err)
	}
}

type richRawFunc func(method string, payload interface{}) ([]byte, error)

func (f richRawFunc) Raw(method string, payload interface{}) ([]byte, error) {
	return f(method, payload)
}
