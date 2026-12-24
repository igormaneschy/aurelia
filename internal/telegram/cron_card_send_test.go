package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// lockedBuffer collects slog output written from dispatcher goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureSlog routes the default logger into a buffer until the test ends.
// Callers must not run in parallel: they replace the process-wide logger.
func captureSlog(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// failingSend returns the same transport error for every send.
type failingSend struct{ err error }

func (f failingSend) Send(telebot.Recipient, interface{}, ...interface{}) (*telebot.Message, error) {
	return nil, f.err
}

// TestCardSendErrorNeverLeaksTokenOrHost: telebot wraps a *url.Error whose URL
// carries the bot token. Neither the error the dispatcher logs nor the logs
// may keep the token or the API host.
func TestCardSendErrorNeverLeaksTokenOrHost(t *testing.T) {
	logs := captureSlog(t)
	bc, store, _ := cardTestController(t)
	job := activationTestJob("card-secret-url")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	if err := store.CreateJobWithActivationCard(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	netErr := &url.Error{Op: "Post", URL: "https://api.telegram.org/botSECRET/sendMessage", Err: errors.New("connection reset by peer")}
	sender := cronCardSender{bc: bc, send: failingSend{err: fmt.Errorf("telebot: %w", netErr)}}
	d := cron.NewActivationCardDispatcher(cron.CardPorts{Store: store, Reviews: bc.activationService(),
		Sender: sender, Policy: cronCardPolicy{bc: bc}, Clock: cronCardClock{}})
	if err := d.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"SECRET", "api.telegram.org"} {
		if strings.Contains(logs.String(), leak) {
			t.Errorf("dispatcher log leaks %q: %s", leak, logs.String())
		}
	}
}

// TestAwaitingCardNeverTruncatesOrOffersAtivar: a pending body under the
// Telegram bound whose rendered card (longer headline plus notes) is at or
// above it must show the too-long note, never a truncated task, and no Ativar.
func TestAwaitingCardNeverTruncatesOrOffersAtivar(t *testing.T) {
	bc, _, _ := cardTestController(t)
	job := activationTestJob("card-boundary")
	job.TargetChatID, job.TargetThreadID = -1001, 9
	review := activationTestReview(job, "abababababababab", "tok", "execute_safe")
	const notes = "\nO chat original está indisponível ou não autorizado; o cartão foi enviado na sua conversa privada e a entrega passou para ela.\n"
	view := cronViewData{Job: job, Review: review, InGroup: true, HereChatID: -1001, HereThreadID: 9, SensitivePatterns: nil}
	boundary := 0
	for n := cronTaskDisplayLimit; n > 0 && boundary == 0; n-- {
		task := strings.Repeat("a", n)
		pending := len(renderConfirmationBody(view, cronConfirmCreatedPending, task))
		card := len(renderConfirmationBody(view, cronConfirmActivationCard, task) + notes)
		if pending < cronTelegramMessageLimit && card >= cronTelegramMessageLimit {
			boundary = n
		}
	}
	if boundary == 0 {
		t.Fatal("setup: no task length puts the pending body under and the card at or above the bound")
	}
	job.Prompt = strings.Repeat("a", boundary)
	rec := &recordingSend{}
	sender := cronCardSender{bc: bc, send: rec}
	err := sender.SendCard(context.Background(), cron.CardMessage{Job: job, Review: review,
		ChatID: -1001, ThreadID: 9, Fallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.texts) != 1 {
		t.Fatalf("want one card, got %d", len(rec.texts))
	}
	if strings.Contains(rec.texts[0], cronTaskTruncatedMarker) {
		t.Error("an awaiting card must never show a truncated task")
	}
	if !strings.Contains(rec.texts[0], cronTaskTooLongNote) {
		t.Errorf("an awaiting card over the bound must show the too-long note, got %q", rec.texts[0])
	}
	if buttons := strings.Join(cronMarkupButtonData(rec.markups[0]), "|"); strings.Contains(buttons, "activate") {
		t.Errorf("an awaiting card over the bound must not offer Ativar, got %q", buttons)
	}
}

var _ = telebot.ModeHTML
