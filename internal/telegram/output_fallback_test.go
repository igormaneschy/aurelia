package telegram

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/telebot.v3"
)

// The plain-text fallback must not send the HTML tags the first attempt used.
func TestPlainTextFallbackSendsNoHTMLTags(t *testing.T) {
	sender := &stubSender{firstSendErr: errors.New("Bad Request: can't parse entities: Can't find end of the entity")}
	if _, err := sendTextWithSender(sender, &telebot.Chat{ID: 1}, "**bold** text", 200, 0); err != nil {
		t.Fatalf("sendTextWithSender returned error: %v", err)
	}
	if len(sender.calls) != 2 {
		t.Fatalf("expected HTML then plain send, got %d calls", len(sender.calls))
	}
	payload, ok := sender.calls[1].what.(string)
	if !ok || strings.ContainsAny(payload, "<>") || !strings.Contains(payload, "bold text") {
		t.Fatalf("plain fallback must carry text without HTML tags, got %#v", sender.calls[1].what)
	}
}

// Telegram's wording for an unclosed entity must trigger the plain-text fallback.
func TestEntityNeedleMatchesTelegramWording(t *testing.T) {
	if !isFormattingRejected(errors.New("Bad Request: can't find end of the entity")) {
		t.Fatal("'can't find end of the entity' must count as a formatting rejection")
	}
}
