package observability

import (
	"context"
	"encoding"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"

	"github.com/igormaneschy/aurelia/internal/redact"
)

// redactingHandler removes Telegram bot tokens from messages, strings and non-text values
// before the wrapped handler formats them. Records are copied, so the caller's record is
// unchanged.
type redactingHandler struct {
	inner slog.Handler
}

func (h redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h redactingHandler) Handle(ctx context.Context, r slog.Record) error {
	jsonFormat := h.writesJSON()
	out := slog.NewRecord(r.Time, r.Level, redact.BotTokens(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttrAt(a, 0, jsonFormat))
		return true
	})
	return h.inner.Handle(ctx, out)
}

func (h redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return redactingHandler{inner: h.inner.WithAttrs(redactAttrs(attrs, 0, h.writesJSON()))}
}

func (h redactingHandler) WithGroup(name string) slog.Handler {
	return redactingHandler{inner: h.inner.WithGroup(name)}
}

// writesJSON reports whether the wrapped handler writes JSON. The format is read from the
// wrapped handler itself, so it cannot disagree with what that handler writes. InitLogger
// builds only text and JSON handlers; any other handler is treated as text.
func (h redactingHandler) writesJSON() bool {
	_, ok := h.inner.(*slog.JSONHandler)
	return ok
}

// maxLogDepth bounds the LogValuer and group levels one attribute may resolve through.
const maxLogDepth = 10

// logLoopMarker replaces a value that is still nested past maxLogDepth.
const logLoopMarker = "<LogValuer loop>"

// nilMarker replaces a value whose method panicked, as fmt and slog print nil pointers.
const nilMarker = "<nil>"

func redactAttrs(attrs []slog.Attr, depth int, jsonFormat bool) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = redactAttrAt(a, depth, jsonFormat)
	}
	return out
}

func redactAttrAt(a slog.Attr, depth int, jsonFormat bool) slog.Attr {
	a.Value = redactValueAt(a.Value, depth, jsonFormat)
	return a
}

// redactValueAt redacts v at the given nesting depth. Past maxLogDepth it stops, so a chain
// of LogValuers or groups that keeps nesting cannot recurse without bound.
func redactValueAt(v slog.Value, depth int, jsonFormat bool) slog.Value {
	if depth > maxLogDepth {
		return slog.StringValue(logLoopMarker)
	}
	switch v.Kind() {
	case slog.KindString:
		return slog.StringValue(redact.BotTokens(v.String()))
	case slog.KindGroup:
		return slog.GroupValue(redactAttrs(v.Group(), depth+1, jsonFormat)...)
	case slog.KindAny:
		return redactAny(v, jsonFormat)
	case slog.KindLogValuer:
		return redactLogValuer(v, depth, jsonFormat)
	}
	return v
}

// redactLogValuer resolves a LogValuer under its own recover, so a typed nil whose
// LogValue panics logs as <nil>, the way slog prints nil pointers.
func redactLogValuer(v slog.Value, depth int, jsonFormat bool) (out slog.Value) {
	defer func() {
		if recover() != nil {
			out = slog.StringValue(nilMarker)
		}
	}()
	return redactValueAt(v.Any().(slog.LogValuer).LogValue(), depth+1, jsonFormat)
}

// redactAny redacts a value that is not text when a token shows in a text the wrapped
// handler writes for it. The value becomes the redacted text; a value without a token
// keeps its type and its output.
func redactAny(v slog.Value, jsonFormat bool) slog.Value {
	forms, ok := valueForms(v.Any(), jsonFormat)
	if !ok {
		return slog.StringValue(nilMarker)
	}
	for _, form := range forms {
		if redacted := redact.BotTokens(form); redacted != form {
			return slog.StringValue(redacted)
		}
	}
	return v
}

// valueForms returns the texts the wrapped handler would write for a. It calls only the
// methods that handler calls, so it adds no call the handler would not make. ok is false
// when one of those methods panics; the handler would panic on it too, so the value is
// logged as <nil> instead.
func valueForms(a any, jsonFormat bool) (forms []string, ok bool) {
	defer func() {
		if recover() != nil {
			forms, ok = nil, false
		}
	}()
	if jsonFormat {
		return jsonForms(a), true
	}
	return textForms(a), true
}

// jsonForms mirrors log/slog's JSON handler (json_handler.go:128-135): an error that is not
// a json.Marshaler is written as its Error text, and any other value by json.Marshal. The
// marshalled text escapes a newline as \n, which hides a token that follows it from the \b
// in the pattern, so the unescaped text is checked too. A byte slice is written as base64,
// so its raw bytes are checked as well.
func jsonForms(a any) []string {
	if err, isErr := a.(error); isErr {
		if _, marshals := a.(json.Marshaler); !marshals {
			return []string{err.Error()}
		}
	}
	var forms []string
	if b, err := json.Marshal(a); err == nil {
		forms = append(forms, jsonUnescaper.Replace(string(b)))
	}
	if bs, ok := byteSliceOf(a); ok {
		forms = append(forms, string(bs))
	}
	return forms
}

var jsonUnescaper = strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\t`, "\t")

// textForms mirrors log/slog's text handler (text_handler.go:103-126): encoding.TextAppender,
// then encoding.TextMarshaler, then a byte slice quoted, then %+v. The %+v form calls Error
// and String, and fmt recovers their panics itself. Text output never calls json.Marshal.
func textForms(a any) []string {
	switch x := a.(type) {
	case encoding.TextAppender:
		b, err := x.AppendText(nil)
		if err != nil {
			return nil
		}
		return []string{string(b)}
	case encoding.TextMarshaler:
		b, err := x.MarshalText()
		if err != nil {
			return nil
		}
		return []string{string(b)}
	}
	if bs, ok := byteSliceOf(a); ok {
		return []string{string(bs)}
	}
	return []string{fmt.Sprintf("%+v", a)}
}

// byteSliceOf matches a slice of bytes of any named type, as log/slog's byteSlice does
// (text_handler.go:136-142).
func byteSliceOf(a any) ([]byte, bool) {
	v := reflect.ValueOf(a)
	if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
		return v.Bytes(), true
	}
	return nil, false
}
