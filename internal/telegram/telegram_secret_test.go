package telegram

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/redact"
	"github.com/igormaneschy/aurelia/internal/transport"
	"gopkg.in/telebot.v3"
)

// telegramFakeToken is built at run time so secret scanners do not flag the source.
func telegramFakeToken() string {
	return strconv.Itoa(123456789) + ":" + strings.Repeat("F", 35)
}

// closedServerURL returns an address that refuses connections, so a Bot API call fails.
func closedServerURL() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()
	return addr
}

// tokenURLErr is the shape net/http returns when a Bot API request fails.
func tokenURLErr(token string, inner error) error {
	return &url.Error{Op: "Get", URL: "https://api.telegram.org/bot" + token + "/getMe", Err: inner}
}

func assertNoToken(t *testing.T, text, token string) {
	t.Helper()
	if strings.Contains(text, token) || strings.Contains(text, strings.Repeat("F", 8)) {
		t.Fatalf("bot token reached output: %q", text)
	}
	if redact.BotTokens(text) != text {
		t.Fatalf("output still matches the token pattern: %q", text)
	}
}

type recordingSender struct {
	texts []string
	err   error
}

func (r *recordingSender) Send(_ telebot.Recipient, what interface{}, _ ...interface{}) (*telebot.Message, error) {
	if s, ok := what.(string); ok {
		r.texts = append(r.texts, s)
	}
	return nil, r.err
}

type failingDeliverer struct{ err error }

func (d failingDeliverer) Send(*telebot.Chat, string, int) (*telebot.Message, error) {
	return nil, d.err
}

func (d failingDeliverer) Edit(*telebot.Message, string) error { return d.err }

func TestSanitizeTelegramErrorKeepsTypedErrorsAndDropsToken(t *testing.T) {
	token := telegramFakeToken()
	t.Run("url error drops the token URL", func(t *testing.T) {
		got := sanitizeTelegramError(token, tokenURLErr(token, errors.New("dial tcp: refused")))
		assertNoToken(t, got.Error(), token)
	})
	t.Run("context cancel stays matchable", func(t *testing.T) {
		got := sanitizeTelegramError(token, tokenURLErr(token, context.Canceled))
		if !errors.Is(got, context.Canceled) {
			t.Fatalf("context.Canceled no longer matches: %v", got)
		}
		assertNoToken(t, got.Error(), token)
	})
	t.Run("telebot API error passes through", func(t *testing.T) {
		api := &telebot.Error{Code: 400, Description: "Bad Request: chat not found"}
		var got *telebot.Error
		if !errors.As(sanitizeTelegramError(token, api), &got) || got != api {
			t.Fatalf("telebot.Error not preserved")
		}
	})
	t.Run("flood wait stays typed", func(t *testing.T) {
		var got telebot.FloodError
		if !errors.As(sanitizeTelegramError(token, telebot.FloodError{RetryAfter: 7}), &got) || got.RetryAfter != 7 {
			t.Fatalf("FloodError not preserved")
		}
	})
	t.Run("group migration stays typed", func(t *testing.T) {
		var got telebot.GroupError
		if !errors.As(sanitizeTelegramError(token, telebot.GroupError{}), &got) {
			t.Fatalf("GroupError not preserved")
		}
	})
	t.Run("plain text with the token is redacted", func(t *testing.T) {
		assertNoToken(t, sanitizeTelegramError(token, errors.New("bad url /bot"+token+"/x")).Error(), token)
	})
	t.Run("nil and token-free errors are unchanged", func(t *testing.T) {
		if sanitizeTelegramError(token, nil) != nil {
			t.Fatal("nil must stay nil")
		}
		plain := errors.New("no secrets here")
		if sanitizeTelegramError(token, plain) != plain {
			t.Fatal("token-free error must be returned as is")
		}
	})
}

func TestNewBotFailureHasNoToken(t *testing.T) {
	token := telegramFakeToken()
	_, err := telebot.NewBot(telebot.Settings{Token: token, URL: closedServerURL()})
	if err == nil {
		t.Fatal("NewBot against a closed server must fail")
	}
	assertNoToken(t, newBotError(token, err).Error(), token)
}

func TestBotOnErrorLogsWithoutToken(t *testing.T) {
	token := telegramFakeToken()
	var buf bytes.Buffer
	oldWriter, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(oldWriter); log.SetFlags(oldFlags) })
	logBotError(token)(tokenURLErr(token, errors.New("EOF")), nil)
	assertNoToken(t, buf.String(), token)
	if buf.Len() == 0 {
		t.Fatal("OnError must still log")
	}
}

func TestErrorReplyRedactsTokenBeforeSend(t *testing.T) {
	token := telegramFakeToken()
	rs := &recordingSender{}
	_ = sendErrorWithSender(rs, &telebot.Chat{ID: 1}, "Erro", "failed "+"https://api.telegram.org/bot"+token+"/getMe", 0)
	if len(rs.texts) == 0 {
		t.Fatal("nothing was sent")
	}
	for _, text := range rs.texts {
		assertNoToken(t, text, token)
	}
}

func TestChatTextRedactsBeforeSplit(t *testing.T) {
	token := telegramFakeToken()
	rs := &recordingSender{}
	text := strings.Repeat("word ", 12) + "https://api.telegram.org/bot" + token + "/getMe tail"
	if _, err := sendTextWithSender(rs, &telebot.Chat{ID: 1}, text, 40, 0); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if len(rs.texts) < 2 {
		t.Fatalf("expected the text to split, got %d chunks", len(rs.texts))
	}
	for _, chunk := range rs.texts {
		assertNoToken(t, chunk, token)
	}
}

func TestChatSendKeepsTypedErrors(t *testing.T) {
	rs := &recordingSender{err: &telebot.Error{Code: 403, Description: "Forbidden"}}
	_, err := sendTextWithSender(rs, &telebot.Chat{ID: 1}, "hi", 100, 0)
	var api *telebot.Error
	if !errors.As(err, &api) {
		t.Fatalf("typed API error lost: %v", err)
	}
}

func TestCronDeliveryErrorHasNoToken(t *testing.T) {
	token := telegramFakeToken()
	bot, err := telebot.NewBot(telebot.Settings{Token: token, URL: closedServerURL(), Offline: true})
	if err != nil {
		t.Fatalf("offline bot: %v", err)
	}
	sendErr := (&botChatSender{bot: bot}).SendWithThread(1, 0, "scheduled report")
	if sendErr == nil {
		t.Fatal("send to a closed server must fail")
	}
	assertNoToken(t, sendErr.Error(), token)
}

func TestProgressSendLogHasNoToken(t *testing.T) {
	token := telegramFakeToken()
	var buf bytes.Buffer
	oldWriter, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(oldWriter); log.SetFlags(oldFlags) })
	p := &progressReporter{deliver: failingDeliverer{err: tokenURLErr(token, errors.New("EOF"))}, chat: &telebot.Chat{ID: 1}}
	p.deliverDisplay("working")
	assertNoToken(t, buf.String(), token)
	if buf.Len() == 0 {
		t.Fatal("progress error must still be logged")
	}
}

func TestDownloadErrorHasNoToken(t *testing.T) {
	token := telegramFakeToken()
	bot, err := telebot.NewBot(telebot.Settings{Token: token, URL: closedServerURL(), Offline: true})
	if err != nil {
		t.Fatalf("offline bot: %v", err)
	}
	bc := &BotController{bot: bot}
	_, dlErr := bc.downloadTelegramFile(&telebot.File{FileID: "file-id"}, "photo.jpg")
	if dlErr == nil {
		t.Fatal("download from a closed server must fail")
	}
	assertNoToken(t, dlErr.Error(), token)
}

func TestTransportErrorsHaveNoToken(t *testing.T) {
	token := telegramFakeToken()
	bot, err := telebot.NewBot(telebot.Settings{Token: token, URL: closedServerURL(), Offline: true})
	if err != nil {
		t.Fatalf("offline bot: %v", err)
	}
	tr := &TelegramTransport{bot: bot}
	_, sendErr := tr.Send(context.Background(), transport.OutgoingMessage{ChatID: 1, Text: "plain"})
	if sendErr == nil {
		t.Fatal("send to a closed server must fail")
	}
	assertNoToken(t, sendErr.Error(), token)
	_, mdErr := tr.Send(context.Background(), transport.OutgoingMessage{ChatID: 1, Text: "**md**", Markdown: true})
	if mdErr == nil {
		t.Fatal("markdown send to a closed server must fail")
	}
	assertNoToken(t, mdErr.Error(), token)
	delErr := tr.Delete(context.Background(), &telebot.Message{ID: 1, Chat: &telebot.Chat{ID: 1}})
	if delErr == nil {
		t.Fatal("delete on a closed server must fail")
	}
	assertNoToken(t, delErr.Error(), token)
}
