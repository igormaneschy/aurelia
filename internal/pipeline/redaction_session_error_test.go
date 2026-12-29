package pipeline

import (
	"fmt"
	"strings"
	"testing"
)

func TestRedactSessionErrorTextRemovesFullPathAndRedactsSecrets(t *testing.T) {
	path := "/Users/alice/.aurelia/sessions/abc123.jsonl"
	err := fmt.Errorf("EIO: i/o error, open '%s' key=sk-abcdefghijklmnopqrstuvwx", path)

	got := RedactSessionErrorText(err, path)

	if strings.Contains(got, "/Users/alice") {
		t.Fatalf("log text kept the session directory: %q", got)
	}
	if !strings.Contains(got, "'abc123.jsonl'") {
		t.Fatalf("log text lost the session base name: %q", got)
	}
	if strings.Contains(got, "sk-abcdef") || !strings.Contains(got, "[API_KEY_REDACTED]") {
		t.Fatalf("synthetic secret not redacted: %q", got)
	}
}

func TestRedactSessionErrorTextNilIsEmpty(t *testing.T) {
	if got := RedactSessionErrorText(nil, "/x/y.jsonl"); got != "" {
		t.Fatalf("nil error text = %q, want empty", got)
	}
}
