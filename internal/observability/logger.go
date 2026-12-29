package observability

import (
	"io"
	"log"
	"log/slog"
	"os"
	"strings"

	"github.com/igormaneschy/aurelia/internal/redact"
)

// LoggerConfig controls the structured logger behaviour.
type LoggerConfig struct {
	// Level controls the minimum log level. Valid values:
	// "debug", "info", "warn", "error". Empty defaults to "info".
	Level string `json:"level"`
	// Format controls output format. Valid values:
	// "text" (default) or "json".
	Format string `json:"format"`
}

// InitLogger configures slog.SetDefault with the given config.
// Must be called once during application bootstrap, after config load.
// Invalid Level or Format values fall back to defaults with a warning.
func InitLogger(cfg LoggerConfig) {
	initLogger(cfg, os.Stderr)
}

func initLogger(cfg LoggerConfig, w io.Writer) {
	level := parseLevel(cfg.Level)
	format := parseFormat(cfg.Format)

	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: level}

	switch format {
	case "json":
		handler = slog.NewJSONHandler(redactingWriter{w: w}, opts)
	default:
		handler = slog.NewTextHandler(redactingWriter{w: w}, opts)
	}

	logger := slog.New(redactingHandler{inner: handler})
	slog.SetDefault(logger)
	bridgeLegacyLog(logger)

	logger.Info("logger initialized", "level", level, "format", format)
}

// bridgeLegacyLog sends the standard log package through the configured slog
// handler so legacy log.Printf lines respect text/json mode instead of adding
// a plain line to a structured stream.
func bridgeLegacyLog(logger *slog.Logger) {
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(&legacyLogWriter{logger: logger})
}

type legacyLogWriter struct {
	logger *slog.Logger
}

func (w *legacyLogWriter) Write(p []byte) (int, error) {
	msg := redact.BotTokens(strings.TrimSpace(string(p)))
	if msg != "" {
		w.logger.Info(msg, "component", "legacy_log")
	}
	return len(p), nil
}

// parseLevel converts a config string to slog.Level.
// Falls back to slog.LevelInfo on invalid input (with a one-time warning).
func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "info", "":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		log.Printf("observability: invalid log_level %q, falling back to info", s)
		return slog.LevelInfo
	}
}

// parseFormat returns the canonical format name.
// Falls back to "text" on invalid input (with a one-time warning).
func parseFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "json":
		return "json"
	case "text", "":
		return "text"
	default:
		log.Printf("observability: invalid log_format %q, falling back to text", s)
		return "text"
	}
}
