package telegram

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"

	telebot "gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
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

// sendRichMessage posts one rich message and returns its id. A success whose
// body cannot be read or has no id is an error, so the caller never records an
// unreliable outbound id as delivered.
func sendRichMessage(caller richRawCaller, chatID int64, threadID int, html string) (int64, error) {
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
	if err := json.Unmarshal(data, &resp); err != nil {
		return 0, fmt.Errorf("rich message response unreadable: %w", err)
	}
	if resp.Result.MessageID == 0 {
		return 0, errors.New("rich message response without message id")
	}
	return resp.Result.MessageID, nil
}

// sendRichReply tries one rich message for markdown. handled=false means nothing
// was sent and the caller must use the classic path. A definite 4xx refusal is
// logged with its reason and falls back; any other failure is uncertain and is
// returned with handled=true so nothing is resent.
func sendRichReply(caller richRawCaller, chatID int64, threadID int, markdown string) (pipelinepkg.DeliveryResult, bool, error) {
	doc, ok := richMarkdownToHTML(markdown)
	if !ok {
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	msgID, err := sendRichMessage(caller, chatID, threadID, doc.HTML)
	if err == nil {
		return pipelinepkg.DeliveryResult{State: pipelinepkg.DeliveryStateDelivered,
			TotalParts: 1, ConfirmedParts: 1, OutboundMessageID: msgID}, true, nil
	}
	if isDefiniteTelegramFailure(err) {
		log.Printf("rich message refused, sending the HTML path: %v", err)
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	return pipelinepkg.DeliveryResult{State: pipelinepkg.DeliveryStateUncertain, Uncertain: true,
		TotalParts: 1, Reason: deliveryReasonNetwork}, true, err
}

// sendRichOrClassic sends text as a rich message when it can, else as the classic HTML.
func sendRichOrClassic(bot *telebot.Bot, chat *telebot.Chat, text string, threadID int) error {
	_, handled, err := sendRichReply(bot, chat.ID, threadID, text)
	if handled {
		return err
	}
	return SendTextWithThread(bot, chat, text, threadID)
}

// trySendRich sends the reply as one rich message when rich_messages is on and the
// sender can post raw requests. A refusal (handled=false) leaves the classic path to
// send; an uncertain result keeps the classic parts pending for /recuperar and never resends here.
func (o telegramPipelineOutput) trySendRich(sender messageSender, req pipelinepkg.DeliveryRequest, text string) (pipelinepkg.DeliveryResult, bool, error) {
	raw, ok := sender.(richRawCaller)
	if !ok || !o.bc.richMessagesEnabled() {
		return pipelinepkg.DeliveryResult{}, false, nil
	}
	result, handled, err := sendRichReply(raw, req.ChatID, req.ThreadID, text)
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
