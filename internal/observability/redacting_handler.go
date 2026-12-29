package observability

import (
	"context"
	"encoding"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/igormaneschy/aurelia/internal/redact"
)

// redactingHandler removes Telegram bot tokens from messages, strings, errors and
// stringers before the wrapped handler formats them. Records are copied, so the
// caller's record is unchanged.
type redactingHandler struct {
	inner slog.Handler
}

func (h redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h redactingHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, redact.BotTokens(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttrAt(a, 0))
		return true
	})
	return h.inner.Handle(ctx, out)
}

func (h redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return redactingHandler{inner: h.inner.WithAttrs(redactAttrs(attrs, 0))}
}

func (h redactingHandler) WithGroup(name string) slog.Handler {
	return redactingHandler{inner: h.inner.WithGroup(name)}
}

// maxLogDepth bounds the LogValuer and group levels one attribute may resolve through.
const maxLogDepth = 10

// logLoopMarker replaces a value that is still nested past maxLogDepth.
const logLoopMarker = "<LogValuer loop>"

func redactAttrs(attrs []slog.Attr, depth int) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = redactAttrAt(a, depth)
	}
	return out
}

func redactAttrAt(a slog.Attr, depth int) slog.Attr {
	a.Value = redactValueAt(a.Value, depth)
	return a
}

// redactValueAt redacts v at the given nesting depth. Past maxLogDepth it stops, so a chain
// of LogValuers or groups that keeps nesting cannot recurse without bound.
func redactValueAt(v slog.Value, depth int) slog.Value {
	if depth > maxLogDepth {
		return slog.StringValue(logLoopMarker)
	}
	switch v.Kind() {
	case slog.KindString:
		return slog.StringValue(redact.BotTokens(v.String()))
	case slog.KindGroup:
		return slog.GroupValue(redactAttrs(v.Group(), depth+1)...)
	case slog.KindAny:
		return redactAny(v)
	case slog.KindLogValuer:
		return redactLogValuer(v, depth)
	}
	return v
}

// redactLogValuer resolves a LogValuer under its own recover, so a typed nil whose
// LogValue panics logs as <nil>, the way slog prints nil pointers.
func redactLogValuer(v slog.Value, depth int) (out slog.Value) {
	defer func() {
		if recover() != nil {
			out = slog.StringValue("<nil>")
		}
	}()
	return redactValueAt(v.Any().(slog.LogValuer).LogValue(), depth+1)
}

// redactAny redacts a value that is not text when a token shows in a form a handler may
// write: the text handler writes %+v, a TextMarshaler's text or a quoted byte slice, and
// the JSON handler writes json.Marshal, which follows nested pointers and base64-encodes
// byte slices. The value becomes the redacted text of the first form that carries a
// token; a value without one keeps its type and its output.
func redactAny(v slog.Value) slog.Value {
	for _, form := range valueForms(v.Any()) {
		if redacted := redact.BotTokens(form); redacted != form {
			return slog.StringValue(redacted)
		}
	}
	return v
}

// valueForms returns the text forms a handler may write for a. fmt recovers panics from
// String and Error methods itself and prints a typed nil as <nil>. A MarshalJSON or
// MarshalText that panics only drops the forms after it, so logging never panics.
func valueForms(a any) (forms []string) {
	defer func() { _ = recover() }()
	forms = append(forms, fmt.Sprintf("%+v", a))
	if b, err := json.Marshal(a); err == nil {
		forms = append(forms, string(b))
	}
	switch x := a.(type) {
	case encoding.TextMarshaler:
		if b, err := x.MarshalText(); err == nil {
			forms = append(forms, string(b))
		}
	case []byte:
		forms = append(forms, string(x))
	case json.RawMessage:
		forms = append(forms, string(x))
	}
	return forms
}
