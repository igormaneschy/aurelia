package telegram

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/igormaneschy/aurelia/internal/redact"
	"gopkg.in/telebot.v3"
)

// telegramAPIHost is the host of every Bot API URL.
const telegramAPIHost = "api.telegram.org"

// sanitizeTelegramError returns err in a form safe to log or return. net/http
// wraps transport failures in *url.Error, and its URL carries the bot token in
// the path, so that wrapper is unwrapped. Context sentinels stay matchable,
// typed telebot API errors carry no URL and pass through unchanged, and any
// remaining text loses the token and the API host.
func sanitizeTelegramError(token string, err error) error {
	if err == nil {
		return nil
	}
	if isTypedAPIError(err) {
		return err
	}
	base := err
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		base = urlErr.Err
	}
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(base, sentinel) {
			return fmt.Errorf("telegram request failed: %w", sentinel)
		}
	}
	message := base.Error()
	redacted := strings.ReplaceAll(message, telegramAPIHost, "[telegram-api]")
	if token != "" {
		redacted = strings.ReplaceAll(redacted, token, "[redacted]")
	}
	redacted = redact.BotTokens(redacted)
	if redacted == message {
		return base
	}
	return errors.New(redacted)
}

// isTypedAPIError is true for the telebot errors that carry no URL and that delivery
// classification reads with errors.As: API errors, flood waits and group migrations.
func isTypedAPIError(err error) bool {
	var apiErr *telebot.Error
	var flood telebot.FloodError
	var group telebot.GroupError
	return errors.As(err, &apiErr) || errors.As(err, &flood) || errors.As(err, &group)
}

// SafeError is sanitizeTelegramError for callers outside this package.
func SafeError(token string, err error) error {
	return sanitizeTelegramError(token, err)
}

// newBotError wraps a NewBot failure. telebot's getMe error carries the token URL.
func newBotError(token string, err error) error {
	return fmt.Errorf("failed to create bot: %w", sanitizeTelegramError(token, err))
}

// logBotError is telebot's default OnError, with the error sanitized before it is logged.
func logBotError(token string) func(error, telebot.Context) {
	return func(err error, c telebot.Context) {
		err = sanitizeTelegramError(token, err)
		if c != nil {
			log.Println(c.Update().ID, err)
			return
		}
		log.Println(err)
	}
}

// safeSend is Send for every chat reply. Its error loses any token URL and keeps the
// typed telebot errors that delivery classification reads.
func safeSend(sender messageSender, chat *telebot.Chat, what interface{}, opts ...interface{}) (*telebot.Message, error) {
	msg, err := sender.Send(chat, what, opts...)
	return msg, sanitizeTelegramError("", err)
}
