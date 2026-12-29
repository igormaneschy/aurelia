package observability

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"strconv"
	"strings"
	"testing"
)

// Synthetic bot tokens in the form internal/redact recognises.
var lgSecret = strings.Repeat("B", 35)

func lgToken(id int) string { return strconv.Itoa(id) + ":" + lgSecret }

type lgStruct struct{ Field string }

type lgInner struct{ URL string }

type lgOuterPtr struct{ Inner *lgInner }

type lgTextMarshal struct{}

func (lgTextMarshal) MarshalText() ([]byte, error) { return []byte(lgToken(123456789)), nil }

type lgJSONMarshal struct{}

func (lgJSONMarshal) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(lgToken(123456789))), nil
}

type lgFailText struct{}

func (lgFailText) MarshalText() ([]byte, error) {
	return nil, errors.New("encode failed: " + lgToken(123456789))
}

type lgFailJSON struct{}

func (lgFailJSON) MarshalJSON() ([]byte, error) {
	return nil, errors.New("encode failed: " + lgToken(123456789))
}

type lgPanicJSON struct{}

func (lgPanicJSON) MarshalJSON() ([]byte, error) { panic("marshal json") }

// logLines runs emit through the real initLogger, writing to a buffer, and returns the output
// of emit alone. Global logger state is restored after the test.
func logLines(t *testing.T, format string, emit func(*slog.Logger)) string {
	t.Helper()
	oldLogger, oldWriter, oldFlags, oldPrefix := slog.Default(), log.Writer(), log.Flags(), log.Prefix()
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
		log.SetPrefix(oldPrefix)
	})
	var buf bytes.Buffer
	initLogger(LoggerConfig{Level: "debug", Format: format}, &buf)
	buf.Reset()
	emit(slog.Default())
	return buf.String()
}

// assertLines checks that every JSON output line parses, and that no line carries the secret.
func assertLines(t *testing.T, name, format, out string) {
	t.Helper()
	if strings.Contains(out, lgSecret) {
		t.Errorf("%s/%s: secret reached the output: %q", name, format, out)
	}
	if format != "json" {
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var v map[string]any
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Errorf("%s/json: line is not valid JSON: %v: %q", name, err, line)
		}
	}
}

type lgCase struct {
	name string
	emit func(l *slog.Logger)
}

func lgCases() []lgCase {
	tok := lgToken(123456789)
	url := "https://api.telegram.org/bot" + tok + "/getMe"
	return []lgCase{
		{"string slice", func(l *slog.Logger) { l.Info("m", "v", []string{"x", tok}) }},
		{"map value", func(l *slog.Logger) { l.Info("m", "v", map[string]string{"k": tok}) }},
		{"map key", func(l *slog.Logger) { l.Info("m", "v", map[string]string{tok: "x"}) }},
		{"struct", func(l *slog.Logger) { l.Info("m", "v", lgStruct{Field: tok}) }},
		{"nested pointer", func(l *slog.Logger) { l.Info("m", "v", lgOuterPtr{Inner: &lgInner{URL: url}}) }},
		{"byte slice", func(l *slog.Logger) { l.Info("m", "v", []byte(tok)) }},
		{"raw message", func(l *slog.Logger) { l.Info("m", "v", json.RawMessage(`{"u":"`+tok+`"}`)) }},
		{"TextMarshaler", func(l *slog.Logger) { l.Info("m", "v", lgTextMarshal{}) }},
		{"json.Marshaler", func(l *slog.Logger) { l.Info("m", "v", lgJSONMarshal{}) }},
		{"error wrapping token", func(l *slog.Logger) {
			l.Info("m", "v", fmt.Errorf("wrap: %w", errors.New("dial "+url)))
		}},
		{"token after newline", func(l *slog.Logger) { l.Info("m", "v", []string{"line one\n" + tok}) }},
		{"token after ESC byte", func(l *slog.Logger) { l.Info("m", "v", "x\x1b"+tok) }},
		{"token after BEL byte", func(l *slog.Logger) { l.Info("m", "v", "x\x07"+tok) }},
		{"token after backspace byte", func(l *slog.Logger) { l.Info("m", "v", "x\b"+tok) }},
		{"token after form feed byte", func(l *slog.Logger) { l.Info("m", "v", "f\f"+tok) }},
		{"token after tab byte", func(l *slog.Logger) { l.Info("m", "v", "a\t"+tok) }},
		{"token after newline byte in []string", func(l *slog.Logger) { l.Info("m", "v", []string{"line one\n" + tok}) }},
		{"failing MarshalText", func(l *slog.Logger) { l.Info("m", "v", lgFailText{}) }},
		{"failing MarshalJSON", func(l *slog.Logger) { l.Info("m", "v", lgFailJSON{}) }},
		{"percent-encoded colon", func(l *slog.Logger) {
			l.Info("m", "v", "https://api.telegram.org/bot"+strings.Replace(tok, ":", "%3A", 1)+"/getMe")
		}},
		{"two tokens in one line", func(l *slog.Logger) {
			l.Info("m", "v", "a "+tok+" b "+lgToken(987654321))
		}},
		{"attribute key", func(l *slog.Logger) { l.Info("m", tok, "v") }},
		{"group name", func(l *slog.Logger) { l.Info("m", slog.Group(tok, "k", "v")) }},
		{"WithAttrs", func(l *slog.Logger) { l.With("k", tok).Info("m") }},
		{"message", func(l *slog.Logger) { l.Info("msg " + tok) }},
	}
}

func TestLoggerRedactsTokenInEveryFormatAndPlace(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		for _, c := range lgCases() {
			out := logLines(t, format, c.emit)
			assertLines(t, c.name, format, out)
		}
	}
}

// TestLoggerKeepsSlogOutputForPanickingMarshaler: slog recovers a panicking MarshalJSON and
// writes its own marker. The wrapper must not panic, and the line must stay valid JSON.
func TestLoggerKeepsSlogOutputForPanickingMarshaler(t *testing.T) {
	out := logLines(t, "json", func(l *slog.Logger) { l.Info("m", "v", lgPanicJSON{}) })
	if !strings.Contains(out, "!PANIC") {
		t.Fatalf("slog's own panic marker is missing: %q", out)
	}
	assertLines(t, "panicking MarshalJSON", "json", out)
}
