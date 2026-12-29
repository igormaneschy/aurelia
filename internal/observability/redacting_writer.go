package observability

import (
	"io"

	"github.com/igormaneschy/aurelia/internal/redact"
)

// redactingWriter redacts each finished log line before it reaches w. slog's handlers make
// one Write per record while holding their mutex (log/slog handler.go:319-321), so a line is
// never split across writes and no token is cut in two. Lines without a token are passed
// through byte for byte. Write reports len(p) bytes on success, even when the redacted line
// is longer or shorter, because callers only check the error.
type redactingWriter struct {
	w io.Writer
}

func (rw redactingWriter) Write(p []byte) (int, error) {
	line := redact.LogLine(string(p))
	if _, err := io.WriteString(rw.w, line); err != nil {
		return 0, err
	}
	return len(p), nil
}
