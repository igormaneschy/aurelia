package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestUsageTableRendersAsRichTable(t *testing.T) {
	stats := &bridge.SessionStats{ContextWindow: 200000, ContextTokens: 121000, ContextUsagePct: 61,
		Cost: 0.0432, AssistantMessages: 18, TotalMessages: 37, InputTokens: 92000, OutputTokens: 14000}
	doc, ok := richMarkdownToHTML(formatSessionUsageTable(stats))
	if !ok {
		t.Fatal("usage table refused by the rich renderer")
	}
	for _, want := range []string{"<table bordered>", "<td align=\"left\">Contexto</td>", "121k / 200k tokens (61%)", "$0.0432"} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("usage table missing %q:\n%s", want, doc.HTML)
		}
	}
}

func TestUsageTableWithoutStatsSaysSo(t *testing.T) {
	if got := formatSessionUsageTable(nil); !strings.Contains(got, "Não consegui ler") {
		t.Errorf("nil stats message = %q", got)
	}
}
