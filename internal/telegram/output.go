package telegram

import (
	"context"
	"errors"
	"github.com/igormaneschy/aurelia/internal/redact"
	stdhtml "html"
	"log"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
)

const telegramMessageLimit = 3900
const interChunkDelay = 200 * time.Millisecond

type messageSender interface {
	Send(to telebot.Recipient, what interface{}, opts ...interface{}) (*telebot.Message, error)
}

func SendText(bot *telebot.Bot, chat *telebot.Chat, text string) error {
	_, err := sendTextWithSender(bot, chat, text, telegramMessageLimit, 0)
	return err
}

func SendTextWithThread(bot *telebot.Bot, chat *telebot.Chat, text string, threadID int) error {
	_, err := sendTextWithSender(bot, chat, text, telegramMessageLimit, threadID)
	return err
}

func sendTextWithSender(sender messageSender, chat *telebot.Chat, text string, limit int, threadID int) (int64, error) {
	text = redact.BotTokens(text)
	// Convert to HTML first, then split — HTML is larger than markdown due to tags
	htmlText := MarkdownToHTML(text)
	chunks := splitHTML(htmlText, limit)
	var lastMsgID int64
	for i, chunk := range chunks {
		isLast := i == len(chunks)-1
		opts := &telebot.SendOptions{
			ParseMode: telebot.ModeHTML,
			ThreadID:  threadID,
		}
		msg, err := sendChunk(sender, chat, chunk, opts)
		if err != nil && isFormattingRejected(err) {
			log.Printf("Send chunk with HTML failed (%v). Retrying as plain text...", err)
			opts = &telebot.SendOptions{ThreadID: threadID}
			msg, err = sendChunk(sender, chat, htmlChunkToPlainText(chunk), opts)
		}
		if err != nil {
			// Unrecoverable chunk error: return 0 so caller knows outbound ID is unreliable.
			return 0, err
		}
		if msg != nil {
			lastMsgID = int64(msg.ID)
		}
		if !isLast {
			time.Sleep(interChunkDelay)
		}
	}
	return lastMsgID, nil
}

func splitTelegramMarkdown(text string, limit int) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return []string{""}
	}

	// Convert to runes once; slicing by rune index is O(1) afterwards. The
	// previous implementation re-decoded the (shrinking) tail on every chunk
	// and bestSplitIndex re-decoded the head too — O(n²) on long replies.
	runes := []rune(trimmed)
	if len(runes) <= limit {
		return []string{trimmed}
	}

	var chunks []string
	for len(runes) > limit {
		splitAt := bestSplitIndexRunes(runes, limit)
		chunk := strings.TrimSpace(string(runes[:splitAt]))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		runes = runes[splitAt:]
		// Drop leading whitespace runes without re-converting the slice.
		for len(runes) > 0 && (runes[0] == ' ' || runes[0] == '\t' || runes[0] == '\n' || runes[0] == '\r') {
			runes = runes[1:]
		}
	}
	if len(runes) > 0 {
		if tail := strings.TrimSpace(string(runes)); tail != "" {
			chunks = append(chunks, tail)
		}
	}
	return chunks
}

// splitCandidates lists the preferred boundary substrings, ordered by
// readability — try paragraph break first, then sentence, then any space.
var splitCandidates = []string{"\n\n", "\n", ". ", " "}

// bestSplitIndexRunes returns a rune index in [0, limit] to split at. The
// returned index is suitable for `runes[:idx]`. Falls back to limit when no
// candidate boundary fits in the window.
func bestSplitIndexRunes(runes []rune, limit int) int {
	if len(runes) <= limit {
		return len(runes)
	}
	for _, candidate := range splitCandidates {
		cr := []rune(candidate)
		// Walk backwards from limit looking for the candidate substring.
		for i := limit - len(cr); i > 0; i-- {
			if runesEqualAt(runes, i, cr) {
				return i
			}
		}
	}
	return limit
}

func runesEqualAt(runes []rune, idx int, needle []rune) bool {
	if idx+len(needle) > len(runes) {
		return false
	}
	for i, r := range needle {
		if runes[idx+i] != r {
			return false
		}
	}
	return true
}

// SendTextReply sends text without reply-to quoting. Kept as a thin alias so
// existing callers do not need to switch to SendText; reply quoting was
// removed in v0.5.0 since the bot is the only participant alongside the user.
func SendTextReply(bot *telebot.Bot, chat *telebot.Chat, text string) error {
	_, err := sendTextReplyWithSender(bot, chat, text, telegramMessageLimit, 0)
	return err
}

func SendTextReplyWithThread(bot *telebot.Bot, chat *telebot.Chat, text string, threadID int) error {
	_, err := sendTextReplyWithSender(bot, chat, text, telegramMessageLimit, threadID)
	return err
}

func sendTextReplyWithSender(sender messageSender, chat *telebot.Chat, text string, limit int, threadID int) (int64, error) {
	text = redact.BotTokens(text)
	// Convert to HTML first, then split — HTML is larger than markdown due to tags
	htmlText := MarkdownToHTML(text)
	chunks := splitHTML(htmlText, limit)
	var lastMsgID int64

	for i, chunk := range chunks {
		isLast := i == len(chunks)-1
		opts := &telebot.SendOptions{
			ParseMode: telebot.ModeHTML,
			ThreadID:  threadID,
		}

		msg, err := safeSend(sender, chat, chunk, opts)
		if err == nil {
			if msg != nil {
				lastMsgID = int64(msg.ID)
			}
			if !isLast {
				time.Sleep(interChunkDelay)
			}
			continue
		}

		log.Printf("Send chunk with HTML failed (%v). Retrying as plain text...", err)
		opts = &telebot.SendOptions{ThreadID: threadID}
		msg, err = safeSend(sender, chat, chunk, opts)
		if err != nil {
			return lastMsgID, err
		}
		if msg != nil {
			lastMsgID = int64(msg.ID)
		}
		if !isLast {
			time.Sleep(interChunkDelay)
		}
	}
	return lastMsgID, nil
}

func ReactToMessage(bot *telebot.Bot, chat *telebot.Chat, messageID int, emoji string) {
	if bot == nil || messageID == 0 || chat == nil {
		return
	}
	enqueueReaction(bot, chat.ID, messageID, emoji)
}

func SendError(bot *telebot.Bot, chat *telebot.Chat, errMsg string) error {
	return sendErrorWithSender(bot, chat, "Erro", errMsg, 0)
}

func SendErrorWithThread(bot *telebot.Bot, chat *telebot.Chat, errMsg string, threadID int) error {
	return sendErrorWithSender(bot, chat, "Erro", errMsg, threadID)
}

func sendErrorWithSender(sender messageSender, chat *telebot.Chat, title, errMsg string, threadID int) error {
	errMsg = redact.BotTokens(errMsg)
	formatted := ErrorMessage(title, errMsg)
	opts := &telebot.SendOptions{
		ParseMode: telebot.ModeHTML,
		ThreadID:  threadID,
	}
	_, err := safeSend(sender, chat, formatted, opts)
	if err == nil {
		return nil
	}

	if !isFormattingRejected(err) {
		return err
	}
	log.Printf("Send error with HTML failed (%v). Retrying as plain text...", err)
	_, err = safeSend(sender, chat, title+"\n\n"+errMsg, &telebot.SendOptions{ThreadID: threadID})
	return err
}

const (
	deliveryMaxChunkAttempts = 10
	deliveryReasonFormat     = "format_rejected"
	deliveryReasonRateLimit  = "rate_limited"
	deliveryReasonNetwork    = "network_uncertain"
	deliveryReasonSendFailed = "send_failed"
)

type chunkDeliveryError struct {
	cause     error
	reason    string
	uncertain bool
}

func (e *chunkDeliveryError) Error() string { return e.cause.Error() }
func (e *chunkDeliveryError) Unwrap() error { return e.cause }

type deliveryWaitFunc func(context.Context, time.Duration) error

func waitForDeliveryDelay(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// SendReplyWithContext delivers the response parts while tracking confirmed
// progress. It implements pipeline.DeliveryOutput for Telegram.
func (o telegramPipelineOutput) SendReplyWithContext(ctx context.Context, req pipelinepkg.DeliveryRequest) (pipelinepkg.DeliveryResult, error) {
	var sender messageSender
	if o.bc != nil && o.bc.deliverySender != nil {
		sender = o.bc.deliverySender
	}
	if sender == nil && o.tg != nil && o.tg.bot != nil {
		sender = o.tg.bot
	}
	if sender == nil {
		return pipelinepkg.DeliveryResult{
			State:          pipelinepkg.DeliveryStateDelivered,
			TotalParts:     1,
			ConfirmedParts: 1,
		}, nil
	}
	text := redact.BotTokens(req.Text)
	if result, handled, err := o.trySendRich(sender, req, text); handled {
		return result, err
	}
	result, pending, err := sendReplyPartsWithContext(
		ctx,
		sender,
		&telebot.Chat{ID: req.ChatID},
		text,
		telegramMessageLimit,
		req.ThreadID,
		nil,
	)
	if o.bc != nil {
		scope := deliveryScope{ChatID: req.ChatID, ThreadID: req.ThreadID, UserID: req.UserID}
		store := o.bc.deliveryStore()
		if len(pending) > 0 && !result.Complete() {
			store.put(scope, &pendingDelivery{
				RunID:      req.RunID,
				Parts:      pending,
				NextPart:   result.ConfirmedParts + 1,
				TotalParts: result.TotalParts,
				Uncertain:  result.Uncertain,
				Reason:     result.Reason,
			})
		} else {
			store.discard(scope)
		}
	}
	return result, err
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

func sendReplyPartsWithContext(
	ctx context.Context,
	sender messageSender,
	chat *telebot.Chat,
	text string,
	limit int,
	threadID int,
	waitFn deliveryWaitFunc,
) (pipelinepkg.DeliveryResult, []string, error) {
	htmlText := MarkdownToHTML(text)
	chunks := splitHTML(htmlText, limit)
	return sendPartsWithContext(ctx, sender, chat, chunks, 1, len(chunks), threadID, waitFn)
}

func sendPartsWithContext(
	ctx context.Context,
	sender messageSender,
	chat *telebot.Chat,
	parts []string,
	firstPart int,
	totalParts int,
	threadID int,
	waitFn deliveryWaitFunc,
) (pipelinepkg.DeliveryResult, []string, error) {
	if waitFn == nil {
		waitFn = waitForDeliveryDelay
	}
	if firstPart < 1 {
		firstPart = 1
	}
	if totalParts <= 0 {
		totalParts = firstPart - 1 + len(parts)
		if totalParts <= 0 {
			totalParts = 1
		}
	}
	result := pipelinepkg.DeliveryResult{
		State:          pipelinepkg.DeliveryStatePending,
		TotalParts:     totalParts,
		ConfirmedParts: firstPart - 1,
	}
	if len(parts) == 0 {
		result.State = pipelinepkg.DeliveryStateDelivered
		return result, nil, nil
	}
	failure := func(reason string, uncertain bool, err error, index int) (pipelinepkg.DeliveryResult, []string, error) {
		if uncertain {
			result.State = pipelinepkg.DeliveryStateUncertain
			result.Uncertain = true
		} else if result.ConfirmedParts > 0 {
			result.State = pipelinepkg.DeliveryStatePartial
		} else {
			result.State = pipelinepkg.DeliveryStateFailed
		}
		result.Reason = reason
		return result, parts[index:], err
	}
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return failure(deliveryContextReason(err), false, err, i)
		}
		msgID, err := sendChunkWithRetries(ctx, sender, chat, part, threadID, waitFn)
		if err != nil {
			reason, uncertain := classifyChunkDeliveryError(err)
			return failure(reason, uncertain, err, i)
		}
		result.ConfirmedParts = firstPart + i
		if msgID != 0 {
			result.OutboundMessageID = msgID
		}
		if i < len(parts)-1 {
			if err := waitFn(ctx, interChunkDelay); err != nil {
				return failure(deliveryContextReason(err), false, err, i+1)
			}
		}
	}
	result.State = pipelinepkg.DeliveryStateDelivered
	return result, nil, nil
}

func sendChunkWithRetries(
	ctx context.Context,
	sender messageSender,
	chat *telebot.Chat,
	htmlChunk string,
	threadID int,
	waitFn deliveryWaitFunc,
) (int64, error) {
	parseHTML := true
	payload := htmlChunk
	plain := ""
	formatRejected := false
	for attempt := 0; attempt < deliveryMaxChunkAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, &chunkDeliveryError{cause: err, reason: deliveryContextReason(err)}
		}
		opts := &telebot.SendOptions{ThreadID: threadID}
		if parseHTML {
			opts.ParseMode = telebot.ModeHTML
		}
		msg, err := safeSend(sender, chat, payload, opts)
		if err == nil {
			if msg != nil {
				return int64(msg.ID), nil
			}
			return 0, nil
		}
		if retryAfter, ok := floodRetryAfter(err); ok {
			if waitErr := waitFn(ctx, time.Duration(retryAfter)*time.Second); waitErr != nil {
				return 0, &chunkDeliveryError{cause: waitErr, reason: deliveryContextReason(waitErr)}
			}
			continue
		}
		if parseHTML && isFormattingRejected(err) {
			formatRejected = true
			if plain == "" {
				plain = htmlChunkToPlainText(htmlChunk)
			}
			log.Printf("Send chunk with HTML rejected (%v). Retrying as plain text...", err)
			parseHTML = false
			payload = plain
			continue
		}
		uncertain := !isDefiniteTelegramFailure(err)
		reason := deliveryReasonSendFailed
		if formatRejected {
			reason = deliveryReasonFormat
		}
		if uncertain {
			reason = deliveryReasonNetwork
		}
		return 0, &chunkDeliveryError{cause: err, reason: reason, uncertain: uncertain}
	}
	return 0, &chunkDeliveryError{
		cause:  errors.New("telegram flood retry limit reached"),
		reason: deliveryReasonRateLimit,
	}
}

func classifyChunkDeliveryError(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	var deliveryErr *chunkDeliveryError
	if errors.As(err, &deliveryErr) {
		return deliveryErr.reason, deliveryErr.uncertain
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return deliveryContextReason(err), false
	}
	return deliveryReasonNetwork, true
}

func deliveryContextReason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	return "canceled"
}

func floodRetryAfter(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	var flood telebot.FloodError
	if errors.As(err, &flood) {
		if flood.RetryAfter <= 0 {
			return 1, true
		}
		return flood.RetryAfter, true
	}
	var apiErr *telebot.Error
	if errors.As(err, &apiErr) && apiErr.Code == 429 {
		return 1, true
	}
	text := strings.ToLower(err.Error())
	if strings.Contains(text, "too many requests") || strings.HasSuffix(strings.TrimSpace(text), "(429)") {
		return 1, true
	}
	return 0, false
}

func isFormattingRejected(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *telebot.Error
	if errors.As(err, &apiErr) && apiErr.Code == 400 && isFormattingErrorText(strings.ToLower(apiErr.Description)) {
		return true
	}
	return isFormattingErrorText(strings.ToLower(err.Error()))
}

func isFormattingErrorText(text string) bool {
	for _, needle := range []string{
		"can't parse entities",
		"can't find end of entity",
		"can't find end of the entity",
		"unsupported start tag",
		"can't parse inline",
	} {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func isDefiniteTelegramFailure(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *telebot.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code >= 400 && apiErr.Code < 500
	}
	text := strings.ToLower(strings.TrimSpace(err.Error()))
	if !strings.HasPrefix(text, "telegram:") && !strings.HasPrefix(text, "telebot:") {
		return false
	}
	code := trailingStatusCode(text)
	return code >= 400 && code < 500
}

func trailingStatusCode(text string) int {
	text = strings.TrimSpace(text)
	if !strings.HasSuffix(text, ")") {
		return 0
	}
	start := strings.LastIndex(text, "(")
	if start < 0 || start+1 >= len(text)-1 {
		return 0
	}
	code := 0
	for _, r := range text[start+1 : len(text)-1] {
		if r < '0' || r > '9' {
			return 0
		}
		code = code*10 + int(r-'0')
	}
	return code
}

func htmlChunkToPlainText(chunk string) string {
	var b strings.Builder
	runes := []rune(chunk)
	for i := 0; i < len(runes); {
		if runes[i] == '<' {
			j := i + 1
			for j < len(runes) && runes[j] != '>' {
				j++
			}
			if j < len(runes) {
				raw := string(runes[i : j+1])
				if _, _, _, ok := parseHTMLTag(raw); ok {
					lower := strings.ToLower(strings.TrimSpace(raw))
					if strings.HasPrefix(lower, "<br") {
						b.WriteRune('\n')
					}
					i = j + 1
					continue
				}
			}
		}
		b.WriteRune(runes[i])
		i++
	}
	return strings.TrimSpace(stdhtml.UnescapeString(b.String()))
}

// maxFloodWait caps how long one chunk waits out a Telegram flood limit. A longer
// wait is returned to the caller instead of holding the handler.
const maxFloodWait = 30 * time.Second

// sendChunk sends one chunk and retries once after a flood limit within maxFloodWait.
// Every other error, timeouts included, is returned without a resend, so a message
// that may already have been delivered is not duplicated.
func sendChunk(sender messageSender, chat *telebot.Chat, chunk string, opts *telebot.SendOptions) (*telebot.Message, error) {
	msg, err := safeSend(sender, chat, chunk, opts)
	var flood telebot.FloodError
	if !errors.As(err, &flood) {
		return msg, err
	}
	wait := time.Duration(flood.RetryAfter) * time.Second
	if wait > maxFloodWait {
		return nil, err
	}
	log.Printf("Hit rate limit in chunk sending. Retrying in %v...", wait)
	time.Sleep(wait)
	return safeSend(sender, chat, chunk, opts)
}
