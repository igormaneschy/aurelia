package pipeline

import (
	"strconv"
	"strings"
	"testing"
)

func TestRedactSecretsRemovesBotTokenBeforeTruncation(t *testing.T) {
	token := strconv.Itoa(123456789) + ":" + strings.Repeat("C", 35)
	// The cut at 66 runes lands inside the token: truncating first would leave its start.
	in := strings.Repeat("x", 20) + " https://api.telegram.org/bot" + token + "/getMe"
	got := redactAndTruncate(in, 66)
	if strings.Contains(got, "CCCC") {
		t.Fatalf("partial token survived truncation: %q", got)
	}
}

func TestRedactSecretsKeepsTimestampsAndHostPorts(t *testing.T) {
	in := "at 2026-12-23T00:04:41Z on 127.0.0.1:8123 chat -5516916555"
	if got := RedactSecrets(in); got != in {
		t.Fatalf("false positive: %q", got)
	}
}
