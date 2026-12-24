package telegram

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"gopkg.in/telebot.v3"
)

func telegramSentPayload(t *testing.T, call sendCall) string {
	t.Helper()
	payload, ok := call.what.(string)
	if !ok {
		t.Fatalf("sent payload type = %T, want string", call.what)
	}
	return payload
}

func assertNoLeakedSecrets(t *testing.T, label, payload string, secrets []string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(payload, secret) {
			t.Fatalf("%s leaked %q: %q", label, secret, payload)
		}
	}
}

// TestCommandErrorSanitizationBoundary pins the end-to-end user-visible error
// contract: handleCommand formats the error through redactedCommandErrorText
// (same RedactSecrets as the log), so both the HTML send and the plain-text
// fallback receive the same pre-redacted string and never leak credentials.
func TestCommandErrorSanitizationBoundary(t *testing.T) {
	t.Parallel()

	ghpFake := "ghp_" + strings.Repeat("c", 36)
	skFake := "sk-" + strings.Repeat("a", 24)
	bearerSecret := "abc123secrettokenXYZ"
	secrets := []string{bearerSecret, skFake, ghpFake}
	inner := errors.New("falha interna: Authorization: Bearer " + bearerSecret + " chave " + skFake + " token " + ghpFake)
	wrapped := fmt.Errorf("comando /debug falhou: %w", inner)
	if !errors.Is(wrapped, inner) {
		t.Fatal("test fixture lost the wrapped cause")
	}

	text := redactedCommandErrorText(wrapped)
	assertNoLeakedSecrets(t, "redacted text", text, secrets)
	if !strings.Contains(text, "REDACTED") {
		t.Fatalf("expected redaction marker in %q", text)
	}
	if !strings.Contains(text, "Erro ao executar comando: comando /debug falhou: falha interna:") {
		t.Fatalf("wrapped cause or command wrapper lost: %q", text)
	}

	chat := &telebot.Chat{ID: 42}
	htmlSender := &stubSender{}
	if err := sendErrorWithSender(htmlSender, chat, "Erro", text, 0); err != nil {
		t.Fatalf("sendErrorWithSender HTML path: %v", err)
	}
	if len(htmlSender.calls) != 1 {
		t.Fatalf("HTML path calls = %d, want 1", len(htmlSender.calls))
	}
	htmlPayload := telegramSentPayload(t, htmlSender.calls[0])
	assertNoLeakedSecrets(t, "HTML payload", htmlPayload, secrets)
	if !strings.Contains(htmlPayload, "REDACTED") || !strings.Contains(htmlPayload, "falha interna:") {
		t.Fatalf("HTML payload lost redaction or cause: %q", htmlPayload)
	}

	fallbackSender := &stubSender{firstSendErr: errors.New("Bad Request: can't parse entities: Can't find end of the entity")}
	if err := sendErrorWithSender(fallbackSender, chat, "Erro", text, 0); err != nil {
		t.Fatalf("sendErrorWithSender fallback path: %v", err)
	}
	if len(fallbackSender.calls) != 2 {
		t.Fatalf("fallback path calls = %d, want 2", len(fallbackSender.calls))
	}
	fallbackPayload := telegramSentPayload(t, fallbackSender.calls[1])
	assertNoLeakedSecrets(t, "fallback payload", fallbackPayload, secrets)
	if fallbackPayload != "Erro\n\n"+text {
		t.Fatalf("fallback payload = %q, want the same pre-redacted string", fallbackPayload)
	}
}
