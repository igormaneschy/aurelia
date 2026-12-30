package telegram

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func rateLimitedReply(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}`))
}

// TestRichRateLimitWaitsBeforeClassic: the advised wait runs before any second request, and the
// rate-limited rich request is not resent.
func TestRichRateLimitWaitsBeforeClassic(t *testing.T) {
	bot, api := newFakeAPIBot(t, rateLimitedReply)
	var waits []time.Duration
	var sentBeforeWait int
	wait := func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		methods, _ := api.calls()
		sentBeforeWait = len(methods)
		return nil
	}
	_, handled, err := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1, wait: wait}, richFixtureTable)
	if handled || err != nil {
		t.Fatalf("rate limited rich request must fall back to the classic path: handled=%v err=%v", handled, err)
	}
	if len(waits) != 1 || waits[0] != 3*time.Second {
		t.Fatalf("advised wait not honoured: %v", waits)
	}
	if sentBeforeWait != 1 {
		t.Fatalf("a request was sent before the wait: %d", sentBeforeWait)
	}
	if methods, _ := api.calls(); len(methods) != 1 {
		t.Fatalf("rate limited rich request was resent: %v", methods)
	}
}

// TestRichRateLimitCancelledWaitLeavesClassicToReport: a cancelled wait sends nothing more here.
func TestRichRateLimitCancelledWaitLeavesClassicToReport(t *testing.T) {
	bot, api := newFakeAPIBot(t, rateLimitedReply)
	wait := func(context.Context, time.Duration) error { return context.Canceled }
	_, handled, _ := sendRichReply(context.Background(), richTarget{caller: bot, chatID: 1, wait: wait}, richFixtureTable)
	if handled {
		t.Fatal("cancelled wait must leave the classic path to report the cancellation")
	}
	if methods, _ := api.calls(); len(methods) != 1 {
		t.Fatalf("cancelled wait still sent requests: %v", methods)
	}
}

// TestRichWorthSendingRule pins the content rule: structure or several classic parts, else classic.
func TestRichWorthSendingRule(t *testing.T) {
	cases := map[string]struct {
		md   string
		want bool
	}{
		"plain":    {"Um parágrafo simples.", false},
		"emphasis": {"Um **parágrafo** com *ênfase*.", false},
		"indented": {"    x = 1", false},
		"table":    {richFixtureTable, true},
		"heading":  {"# Título", true},
		"task":     {"- [x] feito", true},
		"details":  {"<details>\n<summary>R</summary>\n\nx\n\n</details>", true},
		"fenced":   {"```go\nx\n```", true},
		"long":     {strings.Repeat("palavra ", 600), true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc, ok := richMarkdownToHTML(c.md)
			if !ok {
				t.Fatal("document refused")
			}
			if got := richWorthSending(doc, c.md); got != c.want {
				t.Fatalf("richWorthSending = %v, want %v", got, c.want)
			}
		})
	}
}
