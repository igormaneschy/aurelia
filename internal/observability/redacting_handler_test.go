package observability

import (
	"bytes"
	"errors"
	"fmt"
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
