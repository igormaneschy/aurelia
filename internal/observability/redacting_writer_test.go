package observability

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"testing"
)

// plainLines runs emit through an unwrapped handler, with the time key removed so that two
// runs give the same bytes.
func plainLines(format string, emit func(*slog.Logger)) []byte {
	var buf bytes.Buffer
	opts := &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}
	var h slog.Handler = slog.NewTextHandler(&buf, opts)
	if format == "json" {
		h = slog.NewJSONHandler(&buf, opts)
	}
	emit(slog.New(h))
	return buf.Bytes()
}

// TestRedactingWriterPassesLinesWithoutTokenByteForByte: a line with no token must reach the
// output exactly as the unwrapped handler wrote it, in both formats.
func TestRedactingWriterPassesLinesWithoutTokenByteForByte(t *testing.T) {
	emitters := []func(*slog.Logger){
		func(l *slog.Logger) { l.Info("plain", "n", 3, "ok", true) },
		func(l *slog.Logger) { l.Info("escapes", "v", "a\x1b\x07\t\"q\"\\", "list", []string{"x\n", "y"}) },
		func(l *slog.Logger) { l.With("k", "v").WithGroup("g").Info("nested", "m", map[string]int{"a": 1}) },
		func(l *slog.Logger) {
			l.Info("url", "u", "https://api.telegram.org/bot123:short/getMe", "addr", "127.0.0.1:8123")
		},
		func(l *slog.Logger) { l.Info("panic", "v", lgPanicJSON{}) },
	}
	for _, format := range []string{"text", "json"} {
		for i, emit := range emitters {
			want := plainLines(format, emit)
			var got bytes.Buffer
			n, err := redactingWriter{w: &got}.Write(want)
			if err != nil {
				t.Fatalf("%s/%d: write failed: %v", format, i, err)
			}
			if n != len(want) || !bytes.Equal(got.Bytes(), want) {
				t.Errorf("%s/%d: changed a line without a token: %q -> %q", format, i, want, got.Bytes())
			}
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestRedactingWriterPropagatesWriteErrors(t *testing.T) {
	n, err := redactingWriter{w: failWriter{}}.Write([]byte("line\n"))
	if err == nil || n != 0 {
		t.Fatalf("write error not propagated: n=%d err=%v", n, err)
	}
}

// Cost of one ordinary line through the redacting writer, against a bare writer.
var benchLine = []byte(`time=2026-12-29T16:30:45.000Z level=INFO msg="sent message" chat=-5516916555 thread=0 user=50929027 duration_ms=412 outcome=ok` + "\n")

func BenchmarkRedactingWriterOrdinaryLine(b *testing.B) {
	w := redactingWriter{w: io.Discard}
	b.SetBytes(int64(len(benchLine)))
	for i := 0; i < b.N; i++ {
		_, _ = w.Write(benchLine)
	}
}

func BenchmarkBareWriterOrdinaryLine(b *testing.B) {
	b.SetBytes(int64(len(benchLine)))
	for i := 0; i < b.N; i++ {
		_, _ = io.Discard.Write(benchLine)
	}
}
