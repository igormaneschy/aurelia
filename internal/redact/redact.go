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

// escapeSeq matches a backslash escape as a log line writes it: \uXXXX, \xXX, or a
// backslash and one character.
var escapeSeq = regexp.MustCompile(`\\(?:u[0-9a-fA-F]{4}|x[0-9a-fA-F]{2}|.)`)

// LogLine returns a finished log line with every bot token replaced by TokenMarker, and never
// fewer than BotTokens finds. An escape such as \n, \t, \b or \u001b ends in a word character,
// so a token after it has no word boundary for botToken's leading \b and would pass. Matching
// therefore runs on a copy where each escape is blanked to spaces of the same length, which
// keeps the byte offsets of line valid. The copy is never written; the escapes in the output are
// unchanged.
func LogLine(line string) string {
	// BotTokens sees the raw line first: slog leaves a value unquoted when it holds a backslash,
	// so \\12345678:<secret> can appear raw and blanking \\1 would hide it.
	line = BotTokens(line)
	if !strings.ContainsAny(line, ":%") {
		return line
	}
	shadow := line
	if strings.Contains(line, `\`) {
		shadow = escapeSeq.ReplaceAllStringFunc(line, func(m string) string {
			return strings.Repeat(" ", len(m))
		})
	}
	spans := botToken.FindAllStringIndex(shadow, -1)
	if spans == nil {
		return line
	}
	var b strings.Builder
	b.Grow(len(line))
	last := 0
	for _, span := range spans {
		b.WriteString(line[last:span[0]])
		b.WriteString(TokenMarker)
		last = span[1]
	}
	b.WriteString(line[last:])
	return b.String()
}
