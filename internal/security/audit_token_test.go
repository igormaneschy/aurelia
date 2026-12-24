package security

import (
	"strconv"
	"strings"
	"testing"
)

func TestAuditRedactionRemovesBotToken(t *testing.T) {
	token := strconv.Itoa(123456789) + ":" + strings.Repeat("D", 35)
	got := redactAuditSensitive("Get \"https://api.telegram.org/bot" + token + "/getMe\"")
	if strings.Contains(got, "DDDD") {
		t.Fatalf("token survived audit redaction: %q", got)
	}
}
