package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"gopkg.in/telebot.v3"
)

// scriptedSender returns the scripted error for each Send, in order; nil means success.
type scriptedSender struct {
	errs  []error
	calls int
}

func (s *scriptedSender) Send(_ telebot.Recipient, _ interface{}, _ ...interface{}) (*telebot.Message, error) {
	i := s.calls
	s.calls++
	if i < len(s.errs) {
		return nil, s.errs[i]
	}
	return &telebot.Message{ID: 9}, nil
}

// telegramFlood returns the FloodError telebot itself produces for a 429 response.
// FloodError keeps its inner error unexported, so a hand-built value cannot be used.
func telegramFlood(t *testing.T, retryAfter int) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprintf(w, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after %d","parameters":{"retry_after":%d}}`, retryAfter, retryAfter)
	}))
	t.Cleanup(srv.Close)
	bot, err := telebot.NewBot(telebot.Settings{Token: telegramFakeToken(), URL: srv.URL, Offline: true})
	if err != nil {
		t.Fatalf("offline bot: %v", err)
	}
	_, sendErr := bot.Send(&telebot.Chat{ID: 1}, "probe")
	return sendErr
}

func TestFloodWaitAboveCapIsReturnedNotResent(t *testing.T) {
	flood := telegramFlood(t, int(maxFloodWait/time.Second)+1)
	sender := &scriptedSender{errs: []error{flood, nil}}
	start := time.Now()
	_, err := sendTextWithSender(sender, &telebot.Chat{ID: 1}, "hello", 100, 0)
	if time.Since(start) > time.Second {
		t.Fatalf("a wait above the cap must return at once, took %v", time.Since(start))
	}
	var floodErr telebot.FloodError
	if !errors.As(err, &floodErr) {
		t.Fatalf("flood error must be returned to the caller: %v", err)
	}
	if sender.calls != 1 {
		t.Fatalf("flood above the cap must not resend, sends = %d", sender.calls)
	}
}

func TestFloodWaitWithinCapRetriesOnce(t *testing.T) {
	sender := &scriptedSender{errs: []error{telegramFlood(t, 1), nil}}
	if _, err := sendTextWithSender(sender, &telebot.Chat{ID: 1}, "hello", 100, 0); err != nil {
		t.Fatalf("flood within the cap must succeed on the single retry: %v", err)
	}
	if sender.calls != 2 {
		t.Fatalf("expected one retry, sends = %d", sender.calls)
	}
}

func TestTimeoutIsNotResent(t *testing.T) {
	timeout := &url.Error{Op: "Post", URL: "https://api.telegram.org/x", Err: context.DeadlineExceeded}
	sender := &scriptedSender{errs: []error{timeout, nil}}
	if _, err := sendTextWithSender(sender, &telebot.Chat{ID: 1}, "hello", 100, 0); err == nil {
		t.Fatal("timeout must be returned")
	}
	if sender.calls != 1 {
		t.Fatalf("timeout must not resend, sends = %d", sender.calls)
	}
	sender = &scriptedSender{errs: []error{timeout, nil}}
	if err := sendErrorWithSender(sender, &telebot.Chat{ID: 1}, "Erro", "x", 0); err == nil {
		t.Fatal("error reply timeout must be returned")
	}
	if sender.calls != 1 {
		t.Fatalf("error reply timeout must not resend, sends = %d", sender.calls)
	}
}

func TestEntityParseErrorFallsBackToPlainText(t *testing.T) {
	parse := &telebot.Error{Code: 400, Description: "Bad Request: can't parse entities: Can't find end of the entity"}
	sender := &scriptedSender{errs: []error{parse, nil}}
	if _, err := sendTextWithSender(sender, &telebot.Chat{ID: 1}, "hello", 100, 0); err != nil {
		t.Fatalf("entity error must fall back to plain text: %v", err)
	}
	if sender.calls != 2 {
		t.Fatalf("expected HTML then plain send, sends = %d", sender.calls)
	}
}
