package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	telebot "gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/redact"
)

// richRawCaller is the part of *telebot.Bot the rich adapter needs.
type richRawCaller interface {
	Raw(method string, payload interface{}) ([]byte, error)
}

type richInput struct {
	HTML                string `json:"html"`
	SkipEntityDetection bool   `json:"skip_entity_detection"`
}

type richMessagePayload struct {
	ChatID   int64     `json:"chat_id"`
	ThreadID int       `json:"message_thread_id,omitempty"`
	Rich     richInput `json:"rich_message"`
}

// richMaxRetryWait caps how long a rate-limited rich request waits before the HTML path sends.
const richMaxRetryWait = time.Minute

// richTarget is where a rich reply goes. wait paces the rate-limit retry; nil uses waitForDeliveryDelay.
type richTarget struct {
	caller   richRawCaller
	wait     deliveryWaitFunc
	chatID   int64
	threadID int
	surface  string // where the reply goes: chat, usage or cron; logged, never sent
}

// sendRichMessage posts one rich message and returns its id. A success whose body cannot be read or
// has no id is an error, so the caller never records an unreliable outbound id as delivered. A panic
// inside Raw becomes an error too: the request may have reached Telegram, so it is uncertain.
func sendRichMessage(caller richRawCaller, chatID int64, threadID int, html string) (msgID int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			msgID, err = 0, fmt.Errorf("rich message request panicked: %v", r)
		}
	}()
	payload := richMessagePayload{ChatID: chatID, ThreadID: threadID,
		Rich: richInput{HTML: html, SkipEntityDetection: true}}
	data, err := caller.Raw("sendRichMessage", payload)
	if err != nil {
		return 0, err
	}
	var resp struct {
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	if jsonErr := json.Unmarshal(data, &resp); jsonErr != nil {
		return 0, fmt.Errorf("rich message response unreadable: %w", jsonErr)
	}
	if resp.Result.MessageID == 0 {
		return 0, errors.New("rich message response without message id")
	}
	return resp.Result.MessageID, nil
}

// sendRichReply tries one rich message for markdown. Secrets are redacted here, the only rich
// entry point. handled=false means nothing was sent and the caller must use the classic path:
// the context is done, the content does not need a rich message, Telegram refused it with 4xx,
// or it was rate limited (the advised wait runs first). Any other failure is uncertain: it is
// returned with handled=true, and nothing is resent.
func sendRichReply(ctx context.Context, t richTarget, markdown string) (pipelinepkg.DeliveryResult, bool, error) {
	if ctx.Err() != nil {
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	markdown = redact.BotTokens(markdown)
	doc, ok := richMarkdownToHTML(markdown)
	if !ok || !richWorthSending(doc, markdown) {
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	msgID, err := sendRichMessage(t.caller, t.chatID, t.threadID, doc.HTML)
	// Rich boundary: no bot token or API host in any returned or logged error (telegram_errors.go).
	err = sanitizeTelegramError("", err)
	if err == nil {
		log.Print(richSentLine(t.surface, doc))
		return pipelinepkg.DeliveryResult{State: pipelinepkg.DeliveryStateDelivered,
			TotalParts: 1, ConfirmedParts: 1, OutboundMessageID: msgID}, true, nil
	}
	if retry, limited := floodRetryAfter(err); limited {
		log.Printf("rich message rate limited, sending the HTML path after the advised wait: %v", err)
		// A rate-limited request was not created. A cancelled wait also falls back: the classic
		// path then reports the cancellation without sending anything.
		_ = t.waitFor(ctx, min(time.Duration(retry)*time.Second, richMaxRetryWait))
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	if isDefiniteTelegramFailure(err) {
		log.Printf("rich message refused, sending the HTML path: %v", err)
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	return pipelinepkg.DeliveryResult{State: pipelinepkg.DeliveryStateUncertain, Uncertain: true,
		TotalParts: 1, Reason: deliveryReasonNetwork}, true, err
}

func (t richTarget) waitFor(ctx context.Context, d time.Duration) error {
	if t.wait == nil {
		return waitForDeliveryDelay(ctx, d)
	}
	return t.wait(ctx, d)
}

// richWorthSending is the content rule (design decision 7): a rich message only when the reply has
// a structure the classic HTML lacks (table, heading, task list, details, fenced code) or when the
// classic HTML would need several parts. Any other reply keeps today's request.
func richWorthSending(doc richDocument, markdown string) bool {
	return doc.Features.any() || len(splitHTML(MarkdownToHTML(markdown), telegramMessageLimit)) > 1
}

// sendRichOrClassic sends text as a rich message when it can, else as the classic HTML.
func sendRichOrClassic(bot *telebot.Bot, chat *telebot.Chat, text string, threadID int, surface string) error {
	_, handled, err := sendRichReply(context.Background(),
		richTarget{caller: bot, chatID: chat.ID, threadID: threadID, surface: surface}, text)
	if handled {
		return err
	}
	return SendTextWithThread(bot, chat, text, threadID)
}

// trySendRich sends the reply as one rich message when rich_messages is on and the
// sender can post raw requests. A refusal (handled=false) leaves the classic path to
// send; an uncertain result keeps the classic parts pending for /recuperar and never resends here.
func (o telegramPipelineOutput) trySendRich(ctx context.Context, sender messageSender, req pipelinepkg.DeliveryRequest, text string) (pipelinepkg.DeliveryResult, bool, error) {
	raw, ok := sender.(richRawCaller)
	if !ok || !o.bc.richMessagesEnabled() {
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	target := richTarget{caller: raw, chatID: req.ChatID, threadID: req.ThreadID, surface: "chat"}
	result, handled, err := sendRichReply(ctx, target, text)
	if !handled {
		return result, false, nil
	}
	scope := deliveryScope{ChatID: req.ChatID, ThreadID: req.ThreadID, UserID: req.UserID}
	store := o.bc.deliveryStore()
	if err == nil {
		store.discard(scope)
		return result, true, nil
	}
	chunks := splitHTML(MarkdownToHTML(text), telegramMessageLimit)
	store.put(scope, &pendingDelivery{
		RunID: req.RunID, Parts: chunks, NextPart: 1, TotalParts: len(chunks),
		Uncertain: true, Reason: result.Reason,
	})
	return pipelinepkg.DeliveryResult{
		State: pipelinepkg.DeliveryStateUncertain, Uncertain: true,
		TotalParts: len(chunks), Reason: result.Reason,
	}, true, err
}

// richMessagesEnabled reports whether the rich_messages flag is on; it is off by default.
func (bc *BotController) richMessagesEnabled() bool {
	return bc != nil && bc.config != nil && bc.config.RichMessages
}

// richSentLine is the one info line for a reply sent as a rich message. It names the surface and
// the counts only: no text, chat id or token.
func richSentLine(surface string, doc richDocument) string {
	return fmt.Sprintf("telegram: rich message sent surface=%s chars=%d blocks=%d", surface, doc.Chars, doc.Blocks)
}
