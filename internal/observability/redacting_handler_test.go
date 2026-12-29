package observability

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"strconv"
	"strings"
	"testing"
)

func tokenURL() string {
	return "https://api.telegram.org/bot" + strconv.Itoa(123456789) + ":" + strings.Repeat("B", 35) + "/getMe"
}

func tokenText() string {
	return strconv.Itoa(123456789) + ":" + strings.Repeat("B", 35)
}

type stringerValue struct{ s string }

func (v stringerValue) String() string { return v.s }

func TestRedactingHandlerRemovesTokenFromEveryShape(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	logger.Info("sent to "+tokenURL(), "text", "bare "+tokenText())
	logger.Info("failed", "err", errors.New("dial "+tokenURL()))
	logger.Info("stringer", "value", stringerValue{s: tokenURL()})
	logger.With("scope", "x").WithGroup("g").Info("grouped", "url", tokenURL())
	logger.Info("group", slog.Group("net", "url", tokenURL()))
	out := buf.String()
	if strings.Contains(out, tokenText()) {
		t.Fatalf("token reached the output: %s", out)
	}
	if !strings.Contains(out, "[TELEGRAM_TOKEN_REDACTED]") {
		t.Fatalf("no marker in output: %s", out)
	}
}

func TestRedactingHandlerLeavesOrdinaryValuesAlone(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	logger.Info("ordinary", "chat", int64(-5516916555), "addr", "127.0.0.1:8123", "err", fmt.Errorf("file.go:12: boom"))
	out := buf.String()
	for _, want := range []string{"chat=-5516916555", "addr=127.0.0.1:8123", "file.go:12: boom"} {
		if !strings.Contains(out, want) {
			t.Fatalf("lost %q: %s", want, out)
		}
	}
}

func TestLegacyLogPrintfRemovesToken(t *testing.T) {
	oldLogger := slog.Default()
	oldWriter := log.Writer()
	oldFlags := log.Flags()
	oldPrefix := log.Prefix()
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
		log.SetPrefix(oldPrefix)
	})
	var buf bytes.Buffer
	initLogger(LoggerConfig{Level: "info", Format: "text"}, &buf)
	log.Printf("Progress send error: %v", errors.New("Post \""+tokenURL()+"\": EOF"))
	if strings.Contains(buf.String(), tokenText()) {
		t.Fatalf("legacy log leaked the token: %s", buf.String())
	}
}

type nilErr struct{ msg string }

func (e *nilErr) Error() string { return e.msg }

type nilStringer struct{ s string }

func (s *nilStringer) String() string { return s.s }

type nilValuer struct{ s string }

func (v *nilValuer) LogValue() slog.Value { return slog.StringValue(v.s) }

func TestRedactingHandlerSurvivesTypedNil(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	var e *nilErr
	var s *nilStringer
	var v *nilValuer
	logger.Info("typed nil values", "err", e, "str", s, "val", v)
	if got := strings.Count(buf.String(), "<nil>"); got < 3 {
		t.Fatalf("typed nil values must log as <nil>, got %d markers: %s", got, buf.String())
	}
}

type selfValuer struct{}

func (selfValuer) LogValue() slog.Value { return slog.AnyValue(selfValuer{}) }

type groupLoopValuer struct{}

func (groupLoopValuer) LogValue() slog.Value {
	return slog.GroupValue(slog.Any("next", groupLoopValuer{}))
}

// A LogValuer that returns itself must stop at the depth bound, not overflow the stack.
func TestRedactingHandlerBoundsSelfReturningLogValuer(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	logger.Info("loop", "v", selfValuer{})
	if !strings.Contains(buf.String(), "<LogValuer loop>") {
		t.Fatalf("self-returning LogValuer must log the loop marker: %s", buf.String())
	}
	if strings.Contains(buf.String(), "LogValue panicked") {
		t.Fatalf("slog resolver text must not return: %s", buf.String())
	}
}

// A chain that alternates between groups and LogValuers shares the same bound.
func TestRedactingHandlerBoundsGroupLogValuerChain(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	logger.Info("chain", "g", groupLoopValuer{})
	if !strings.Contains(buf.String(), "<LogValuer loop>") {
		t.Fatalf("alternating group and LogValuer chain must log the loop marker: %s", buf.String())
	}
}

// Non-text values in slog.Any. The text handler renders them through TextMarshaler,
// a quoted []byte, or %+v; the JSON handler through json.Marshal. The token must not
// survive in either form, so each case is checked in both.

type tokenInStruct struct{ Field string }

type innerURL struct{ URL string }

type outerPtr struct{ Inner *innerURL }

type textMarshalToken struct{}

func (textMarshalToken) MarshalText() ([]byte, error) { return []byte(tokenText()), nil }

type plainTextMarshal struct{}

func (plainTextMarshal) MarshalText() ([]byte, error) { return []byte("plain text"), nil }

type jsonMarshalToken struct{}

func (jsonMarshalToken) MarshalJSON() ([]byte, error) { return []byte(strconv.Quote(tokenText())), nil }

type tokenNestedValue struct {
	name string
	val  any
}

func tokenValueCases() []tokenNestedValue {
	tok := tokenText()
	return []tokenNestedValue{
		{"[]string", []string{"x", tok}},
		{"map[string]string", map[string]string{"k": tok}},
		{"struct", tokenInStruct{Field: tok}},
		{"nested pointer", outerPtr{Inner: &innerURL{URL: tokenURL()}}},
		{"[]byte", []byte(tok)},
		{"json.RawMessage", json.RawMessage(`{"u":"` + tok + `"}`)},
		{"TextMarshaler", textMarshalToken{}},
		{"json.Marshaler", jsonMarshalToken{}},
		{"error wrapping token", fmt.Errorf("wrap: %w", errors.New(tokenURL()))},
		{"token after newline", []string{"line one\n" + tok}},
	}
}

// formats returns one logger per supported format, each wrapped by the redacting handler.
func formats(buf *bytes.Buffer) map[string]*slog.Logger {
	return map[string]*slog.Logger{
		"text": slog.New(redactingHandler{inner: slog.NewTextHandler(buf, nil)}),
		"json": slog.New(redactingHandler{inner: slog.NewJSONHandler(buf, nil)}),
	}
}

func assertNoToken(t *testing.T, name, format, out string) {
	t.Helper()
	if strings.Contains(out, tokenText()) {
		t.Errorf("%s/%s: token reached the output: %s", name, format, out)
	}
	if b64 := base64.StdEncoding.EncodeToString([]byte(tokenText())); strings.Contains(out, b64) {
		t.Errorf("%s/%s: base64 of token reached the output: %s", name, format, out)
	}
}

func TestRedactingHandlerRedactsNonTextValuesInBothFormats(t *testing.T) {
	for _, c := range tokenValueCases() {
		var buf bytes.Buffer
		for format, logger := range formats(&buf) {
			buf.Reset()
			logger.Info("value", "v", c.val)
			assertNoToken(t, c.name, format, buf.String())
		}
	}
}

func TestRedactingHandlerRedactsNonTextValueInWithAttrsAndGroup(t *testing.T) {
	val := []string{tokenText()}
	var buf bytes.Buffer
	for format, logger := range formats(&buf) {
		buf.Reset()
		logger.With("with", val).WithGroup("g").Info("attrs")
		assertNoToken(t, "WithAttrs", format, buf.String())
		buf.Reset()
		logger.Info("group", slog.Group("net", "v", val))
		assertNoToken(t, "group", format, buf.String())
	}
}

// TestRedactingHandlerKeepsNonTextValuesWithoutToken compares the wrapped handler with an
// unwrapped one for the same value. The time key is dropped so the lines can be equal.
func TestRedactingHandlerKeepsNonTextValuesWithoutToken(t *testing.T) {
	noTime := &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}
	plain := []any{[]string{"a", "b"}, map[string]string{"k": "v"}, tokenInStruct{Field: "ok"},
		outerPtr{Inner: &innerURL{URL: "https://example.test"}}, []byte("plain"),
		json.RawMessage(`{"ok":true}`), plainTextMarshal{}, 42}
	for _, v := range plain {
		for _, mk := range []func(io.Writer) slog.Handler{
			func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, noTime) },
			func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, noTime) },
		} {
			var wrapped, bare bytes.Buffer
			slog.New(redactingHandler{inner: mk(&wrapped)}).Info("m", "v", v)
			slog.New(mk(&bare)).Info("m", "v", v)
			if wrapped.String() != bare.String() {
				t.Fatalf("value without token changed: %q != %q", wrapped.String(), bare.String())
			}
		}
	}
}

// countingJSON counts MarshalJSON calls through a shared counter.
type countingJSON struct{ Calls *int }

func (c countingJSON) MarshalJSON() ([]byte, error) {
	*c.Calls++
	return []byte(`"x"`), nil
}

// probeError is an error with an exported field that would marshal through countingJSON.
type probeError struct{ Hook countingJSON }

func (probeError) Error() string { return "probe failed" }

// TestRedactingHandlerDoesNotMarshalPlainErrors: the wrapped handler writes an error through
// Error (JSON) or %+v (text), so the wrapper must not call MarshalJSON on it in either format.
func TestRedactingHandlerDoesNotMarshalPlainErrors(t *testing.T) {
	calls := 0
	var buf bytes.Buffer
	for format, logger := range formats(&buf) {
		buf.Reset()
		logger.Info("err", "err", probeError{Hook: countingJSON{Calls: &calls}})
		if calls != 0 {
			t.Fatalf("%s: plain error was marshalled %d times", format, calls)
		}
	}
}

// TestRedactingHandlerDoesNotMarshalValuesInTextMode: text output never calls json.Marshal,
// so the wrapper must not run a value's MarshalJSON in text mode.
func TestRedactingHandlerDoesNotMarshalValuesInTextMode(t *testing.T) {
	calls := 0
	var buf bytes.Buffer
	logger := slog.New(redactingHandler{inner: slog.NewTextHandler(&buf, nil)})
	logger.Info("value", "v", struct{ Hook countingJSON }{Hook: countingJSON{Calls: &calls}})
	if calls != 0 {
		t.Fatalf("text mode marshalled the value %d times", calls)
	}
}

type panicJSON struct{}

func (panicJSON) MarshalJSON() ([]byte, error) { panic("marshal json") }

type panicText struct{}

func (panicText) MarshalText() ([]byte, error) { panic("marshal text") }

// TestRedactingHandlerSurvivesTypedNilAndPanickingMethods: a typed nil error or Stringer and
// panicking MarshalJSON or MarshalText must not panic the logger in either format.
func TestRedactingHandlerSurvivesTypedNilAndPanickingMethods(t *testing.T) {
	var nilE *nilErr
	var nilS *nilStringer
	values := []any{nilE, nilS, panicJSON{}, panicText{}}
	var buf bytes.Buffer
	for format, logger := range formats(&buf) {
		for _, v := range values {
			buf.Reset()
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s: logging %T panicked: %v", format, v, r)
					}
				}()
				logger.Info("v", "v", v)
			}()
		}
	}
}
