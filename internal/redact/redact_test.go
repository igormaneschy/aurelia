package redact

import (
	"strconv"
	"strings"
	"testing"
)

// fakeToken is built at run time so secret scanners do not flag the source.
func fakeToken(id int, secretLen int) string {
	return strconv.Itoa(id) + ":" + strings.Repeat("A", secretLen)
}

func TestBotTokensRedactsTokenForms(t *testing.T) {
	token := fakeToken(123456789, 35)
	cases := map[string]string{
		"url":         "Get \"https://api.telegram.org/bot" + token + "/getMe\": dial tcp",
		"bare":        "token " + token + " rejected",
		"long secret": "/bot" + fakeToken(1234567, 40) + "/getUpdates",
		"file path":   "https://api.telegram.org/file/bot" + token + "/photos/x.jpg",
	}
	for name, in := range cases {
		out := BotTokens(in)
		if strings.Contains(out, "AAAA") || strings.Contains(out, token) {
			t.Fatalf("%s: token survived: %q", name, out)
		}
		if !strings.Contains(out, TokenMarker) {
			t.Fatalf("%s: no marker in %q", name, out)
		}
	}
}

func TestBotTokensKeepsTextWithoutTokens(t *testing.T) {
	kept := []string{
		"2026-12-23T00:04:41Z level=INFO",
		"chat=-5516916555 thread=0 user=50929027",
		"listening on 127.0.0.1:8123/api",
		"internal/telegram/output.go:123:45 failed",
		"sha256:4f3a9c0d7e1b2a8f6c5d4e3b2a190817",
		"step 12345678: ok",
		"ids 1234567890:short",
		"plain text without any colon",
	}
	for _, in := range kept {
		if out := BotTokens(in); out != in {
			t.Fatalf("changed non-token text: %q -> %q", in, out)
		}
	}
}

func TestBotTokensRedactsPercentEncodedColon(t *testing.T) {
	token := fakeToken(123456789, 35)
	encoded := strings.Replace(token, ":", "%3A", 1)
	for _, in := range []string{"/bot" + encoded + "/getMe", "token " + encoded + " rejected"} {
		if out := BotTokens(in); strings.Contains(out, "AAAA") {
			t.Fatalf("percent-encoded token survived: %q", out)
		}
	}
}

// The percent-encoded colon form must be replaced exactly, both after the bot prefix and bare.
func TestBotTokensReplacesPercentEncodedTokenExactly(t *testing.T) {
	encoded := strings.Replace(fakeToken(123456789, 35), ":", "%3A", 1)
	if got, want := BotTokens("/bot"+encoded+"/getMe"), "/"+TokenMarker+"/getMe"; got != want {
		t.Fatalf("bot-prefixed %%3A token: got %q, want %q", got, want)
	}
	if got, want := BotTokens("id "+encoded), "id "+TokenMarker; got != want {
		t.Fatalf("bare %%3A token: got %q, want %q", got, want)
	}
}

// TestLogLineRedactsTokenAfterEscapes: a token after an escape in a finished line is redacted,
// and the escape text stays. The digits of \u0007 must not merge with the token's digits.
func TestLogLineRedactsTokenAfterEscapes(t *testing.T) {
	tok := fakeToken(123456789, 35)
	other := fakeToken(987654321, 35)
	cases := map[string]string{
		`x\u0007` + tok: `x\u0007` + TokenMarker,
		`x\u001b` + tok: `x\u001b` + TokenMarker,
		`x\x1b` + tok:   `x\x1b` + TokenMarker,
		`a\n` + tok:     `a\n` + TokenMarker,
		`a\t` + tok:     `a\t` + TokenMarker,
		`a\b` + tok:     `a\b` + TokenMarker,
		`a\f` + tok:     `a\f` + TokenMarker,
		"/bot" + strings.Replace(tok, ":", "%3A", 1) + "/getMe": "/" + TokenMarker + "/getMe",
		"a " + tok + " b " + other:                              "a " + TokenMarker + " b " + TokenMarker,
		`{"u":"\n` + tok + `"}`:                                 `{"u":"\n` + TokenMarker + `"}`,
	}
	for in, want := range cases {
		if got := LogLine(in); got != want {
			t.Fatalf("LogLine(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestLogLineKeepsLinesWithoutTokens: text with escapes but no token is returned unchanged,
// including a long line, so the cost stays linear in the line length.
func TestLogLineKeepsLinesWithoutTokens(t *testing.T) {
	for _, in := range []string{`plain \n text \u0041`, `/d/x.jsonl \x1b`, strings.Repeat(`a\n b=c/d `, 100000)} {
		if got := LogLine(in); got != in {
			t.Fatalf("LogLine changed a line without a token (len %d)", len(in))
		}
	}
}

// TestLogLineRedactsTokenAfterBackslashDigit: slog's text handler leaves a value unquoted when it
// holds a backslash, so \12345678:<secret> can reach LogLine raw. Blanking the escape \1 first
// would leave seven digits and miss the token. BotTokens runs before the shadow pass.
func TestLogLineRedactsTokenAfterBackslashDigit(t *testing.T) {
	tok := fakeToken(12345678, 35)
	in := "v=\\" + tok
	want := "v=\\" + TokenMarker
	if got := LogLine(in); got != want {
		t.Fatalf("LogLine(%q) = %q, want %q", in, got, want)
	}
}

// TestLogLineRedactsBotURLAfterBackslashB: \bbot is a backspace escape followed by a bot URL
// path. The escape text stays in the output; only the token is replaced.
func TestLogLineRedactsBotURLAfterBackslashB(t *testing.T) {
	in := "\\bbot123456:" + strings.Repeat("A", 35)
	want := "\\b" + TokenMarker
	if got := LogLine(in); got != want {
		t.Fatalf("LogLine(%q) = %q, want %q", in, got, want)
	}
}
