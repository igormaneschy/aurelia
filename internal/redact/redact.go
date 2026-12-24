// Package redact removes Telegram bot tokens from text. It has no dependencies, so the
// logger, pipeline, security and bridge packages can share one pattern.
package redact

import (
	"regexp"
	"strings"
)

// TokenMarker replaces a bot token.
const TokenMarker = "[TELEGRAM_TOKEN_REDACTED]"

// botToken matches a token written as bot<id>:<secret> (a Bot API URL path or a log
// message) or on its own as
// <id>:<35-character secret>. The secret alphabet is letters, digits, _ and -.
var botToken = regexp.MustCompile(`\bbot\d{6,}(?::|%3A)[A-Za-z0-9_-]{30,}|\b\d{8,}(?::|%3A)[A-Za-z0-9_-]{35}\b`)

// BotTokens returns s with every bot token replaced by TokenMarker. Text without a
// colon or percent sign, which every token has, is returned without a regular expression run.
func BotTokens(s string) string {
	if !strings.ContainsAny(s, ":%") || !botToken.MatchString(s) {
		return s
	}
	return botToken.ReplaceAllString(s, TokenMarker)
}
