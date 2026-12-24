package bridge

import (
	"strconv"
	"strings"
	"testing"
)

func TestBridgeTextRedactionRemovesBotToken(t *testing.T) {
	token := strconv.Itoa(123456789) + ":" + strings.Repeat("E", 35)
	got := redactBridgeText("error at bot" + token)
	if strings.Contains(got, "EEEE") {
		t.Fatalf("token survived bridge redaction: %q", got)
	}
}
