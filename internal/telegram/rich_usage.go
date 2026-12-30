package telegram

import (
	"fmt"
	"strings"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// formatSessionUsageTable renders /usage as a small markdown table for the rich path.
func formatSessionUsageTable(stats *bridge.SessionStats) string {
	if stats == nil {
		return "📊 Não consegui ler o uso da sessão agora. Tente novamente em instantes."
	}
	var contextRow string
	switch {
	case stats.ContextWindow > 0:
		contextRow = fmt.Sprintf("%s / %s tokens (%.0f%%)",
			formatTokenCount(int64(stats.ContextTokens)), formatTokenCount(int64(stats.ContextWindow)), stats.ContextUsagePct)
	case stats.ContextUsagePct > 0:
		contextRow = fmt.Sprintf("%.0f%% da janela", stats.ContextUsagePct)
	default:
		contextRow = "indisponível nesta janela"
	}
	rows := [][2]string{
		{"Contexto", contextRow},
		{"Custo acumulado", fmt.Sprintf("$%.4f", stats.Cost)},
		{"Respostas", fmt.Sprintf("%d", stats.AssistantMessages)},
		{"Mensagens", fmt.Sprintf("%d", stats.TotalMessages)},
		{"Billing in / out", fmt.Sprintf("%s / %s tokens",
			formatTokenCount(int64(stats.InputTokens)), formatTokenCount(int64(stats.OutputTokens)))},
	}
	var b strings.Builder
	b.WriteString("## Uso da sessão\n\n| Métrica | Valor |\n|:--|--:|\n")
	for _, row := range rows {
		b.WriteString("| " + row[0] + " | " + row[1] + " |\n")
	}
	return b.String()
}
