package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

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
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("telegram request failed: %w", sentinel)
		}
	}
	var apiErr *telebot.Error
	if errors.As(err, &apiErr) {
		return err
	}
	message := err.Error()
	redacted := strings.ReplaceAll(message, telegramAPIHost, "[telegram-api]")
	if token != "" {
		redacted = strings.ReplaceAll(redacted, token, "[redacted]")
	}
	if redacted == message {
		return err
	}
	return errors.New(redacted)
}
