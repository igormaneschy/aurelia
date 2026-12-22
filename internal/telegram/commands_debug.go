package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/runlog"
)

// isOwner checks whether the sender is the designated owner user.
func (bc *BotController) isOwner(c telebot.Context) bool {
	senderID := safeSenderID(c.Sender())
	if bc.config != nil && senderID == bc.config.DefaultOwnerUserIDOrFallback() {
		return true
	}
	if bc.userStore == nil {
		return false
	}
	profile, err := bc.userStore.Get(senderID)
	return err == nil && profile != nil && profile.IsOwner
}

// cmdUsers lists all authorized users (owner only).
func (bc *BotController) cmdUsers(c telebot.Context) (string, error) {
	if !bc.isOwner(c) {
		return "Permissão negada.", nil
	}
	profiles, err := bc.userStore.List()
	if err != nil {
		return "", err
	}
	var lines []string
	lines = append(lines, "**Usuários autorizados**\n")
	for _, p := range profiles {
		status := "onboarded"
		if p.OnboardedAt.IsZero() {
			status = "pending"
		}
		lines = append(lines, fmt.Sprintf("- %s (id: %d, lang: %s, %s)", p.Name, p.UserID, p.Language, status))
	}
	return strings.Join(lines, "\n"), nil
}

// cmdForgetMe deletes the sender's data and sends a confirmation via inline buttons.
func (bc *BotController) cmdForgetMe(c telebot.Context) (string, error) {
	senderID := safeSenderID(c.Sender())
	if senderID == 0 {
		return "", fmt.Errorf("invalid sender")
	}

	// Check if user is the only one in whitelist
	if len(bc.config.TelegramAllowedUserIDs) <= 1 {
		return "Você é o único user configurado. Use o comando CLI para resetar.", nil
	}

	// Show confirmation inline buttons
	markup := &telebot.ReplyMarkup{}
	btnConfirm := markup.Data("Confirmar", "forget_me_confirm", fmt.Sprintf("%d", senderID))
	btnCancel := markup.Data("Cancelar", "forget_me_cancel", fmt.Sprintf("%d", senderID))
	markup.Inline(markup.Row(btnConfirm, btnCancel))

	_, err := bc.bot.Send(c.Chat(), "Tem certeza que deseja apagar todos os seus dados?", &telebot.SendOptions{
		ReplyMarkup: markup,
		ThreadID:    c.Message().ThreadID,
	})
	return "", err
}

// ---------------------------------------------------------------------------
// Debug commands (owner only)
// ---------------------------------------------------------------------------

// cmdDebugLast returns a formatted summary of the latest run for a chat/thread.
// Owner-only diagnostic: it deliberately reads the chat-wide Latest row (any
// user, including legacy user_id=0 rows) so the owner can inspect state that
// user-scoped views intentionally hide.
func (bc *BotController) cmdDebugLast(chatID int64, threadID int) (string, error) {
	if bc.runLog == nil {
		return "Observabilidade desativada (sem runlog).", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	r, err := bc.runLog.Latest(ctx, chatID, threadID)
	if err != nil {
		return "", fmt.Errorf("buscar última execução: %w", err)
	}
	if r == nil {
		return "Nenhuma execução encontrada para este chat.", nil
	}

	return formatTelegramRunSummary(r), nil
}

// cmdDebugRun returns a compact timeline for a specific run (by RunID prefix or full ID).
func (bc *BotController) cmdDebugRun(chatID int64, threadID int, text string) (string, error) {
	if bc.runLog == nil {
		return "Observabilidade desativada (sem runlog).", nil
	}

	// Extract run_id from command text: "/debug run 01HX..." or "execucao 01HX..."
	runID := extractRunID(text)
	if runID == "" {
		return "Uso: /debug run <run_id>\n\nUse /debug last para ver o último run_id.", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	r, err := bc.runLog.GetRun(ctx, runID)
	if err != nil {
		return "", fmt.Errorf("buscar execução: %w", err)
	}
	if r == nil {
		return fmt.Sprintf("Execução %q não encontrada.", runID), nil
	}

	events, err := bc.runLog.ListEvents(ctx, runID)
	if err != nil {
		return "", fmt.Errorf("listar eventos da execução %s: %w", runID, err)
	}
	return formatTelegramRunDetail(r, events), nil
}

// cmdDebugErrors returns recent failed/timed-out runs for this chat.
func (bc *BotController) cmdDebugErrors() (string, error) {
	if bc.runLog == nil {
		return "Observabilidade desativada (sem runlog).", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	runs, err := bc.runLog.ListRuns(ctx, 0, 20)
	if err != nil {
		return "", fmt.Errorf("listar execuções: %w", err)
	}

	var failed []runlog.RunRecord
	for _, r := range runs {
		if r.Status == runlog.RunFailed || r.Status == runlog.RunTimedOut {
			failed = append(failed, r)
		}
	}
	if len(failed) == 0 {
		return "Nenhuma execução com erro encontrada.", nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "❌ Últimos %d erros:\n\n", len(failed))
	for _, r := range failed {
		errMsg := r.Error
		if r.TimeoutOrigin != "" {
			errMsg = r.TimeoutOrigin
		}
		if errMsg == "" {
			errMsg = "(sem detalhe)"
		}
		dur := time.Duration(r.DurationMs) * time.Millisecond
		fmt.Fprintf(&sb, "• run=%s status=%s dur=%s\n  erro: %s\n",
			shortRunID(r.RunID), r.Status, dur.Round(time.Second), truncateTelegram(errMsg, 200))
	}
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// Formatting helpers
// ---------------------------------------------------------------------------

func shortRunID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func truncateTelegram(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

// extractRunID extracts a run_id from a command text like "/debug run 01HX...".
// Returns empty string if no valid-looking ID is found.
func extractRunID(text string) string {
	// Remove command prefix, keep the rest.
	fields := strings.Fields(text)
	for _, f := range fields {
		if strings.HasPrefix(f, "run-") || len(f) >= 10 {
			return f
		}
	}
	// Fallback: return the last field only if it looks like a run ID.
	if len(fields) > 0 {
		last := fields[len(fields)-1]
		// Skip known command words that are not run IDs.
		switch last {
		case "/debug", "debug", "run", "last", "errors":
			return ""
		}
		return last
	}
	return ""
}

// formatTelegramRunSummary builds a concise /debug last output.
func formatTelegramRunSummary(r *runlog.RunRecord) string {
	var sb strings.Builder
	sb.WriteString("🔎 Última execução\n")

	fmt.Fprintf(&sb, "run: %s · status: %s", shortRunID(r.RunID), r.Status)
	if r.DurationMs > 0 {
		dur := time.Duration(r.DurationMs) * time.Millisecond
		fmt.Fprintf(&sb, " · %s", dur.Round(time.Second))
	}
	sb.WriteString("\n")

	if r.UserID > 0 || r.ChatID > 0 {
		fmt.Fprintf(&sb, "user: %d · chat: %d\n", r.UserID, r.ChatID)
	}
	if r.Provider != "" || r.Model != "" {
		fmt.Fprintf(&sb, "model: %s/%s\n", r.Provider, r.Model)
	}
	if r.CWD != "" {
		fmt.Fprintf(&sb, "cwd: %s\n", r.CWD)
	}
	if r.CostUSD > 0 || r.InputTokens > 0 {
		fmt.Fprintf(&sb, "cost: $%.4f · tokens: %d in / %d out", r.CostUSD, r.InputTokens, r.OutputTokens)
		if r.UsedFallback {
			sb.WriteString(" ⚠️ fallback")
		}
		sb.WriteString("\n")
	}
	if r.Error != "" {
		fmt.Fprintf(&sb, "error: %s\n", truncateTelegram(r.Error, 150))
	}
	if r.TimeoutOrigin != "" {
		fmt.Fprintf(&sb, "timeout: %s\n", r.TimeoutOrigin)
	}
	if r.EntryPoint != "" {
		fmt.Fprintf(&sb, "entrypoint: %s\n", r.EntryPoint)
	}

	return sb.String()
}

// formatTelegramRunDetail builds a detailed run view with timeline.
func formatTelegramRunDetail(r *runlog.RunRecord, events []runlog.RunEvent) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "📋 Execução %s\n\n", r.RunID)
	fmt.Fprintf(&sb, "Status: %s\n", r.Status)
	if r.EntryPoint != "" {
		fmt.Fprintf(&sb, "Entrypoint: %s\n", r.EntryPoint)
	}
	if r.AgentName != "" {
		fmt.Fprintf(&sb, "Agent: %s\n", r.AgentName)
	}
	fmt.Fprintf(&sb, "Provider: %s\n", r.Provider)
	fmt.Fprintf(&sb, "Model: %s\n", r.Model)
	if r.DurationMs > 0 {
		dur := time.Duration(r.DurationMs) * time.Millisecond
		fmt.Fprintf(&sb, "Duração: %s\n", dur.Round(time.Millisecond))
	}
	if r.InputTokens > 0 || r.OutputTokens > 0 {
		fmt.Fprintf(&sb, "Tokens: %d in / %d out\n", r.InputTokens, r.OutputTokens)
	}
	if r.CostUSD > 0 {
		fmt.Fprintf(&sb, "Custo: $%.4f\n", r.CostUSD)
	}
	if r.Error != "" {
		fmt.Fprintf(&sb, "Erro: %s\n", truncateTelegram(r.Error, 200))
	}
	if r.TimeoutOrigin != "" {
		fmt.Fprintf(&sb, "Timeout: %s\n", r.TimeoutOrigin)
	}
	if r.UsedFallback {
		sb.WriteString("Fallback: sim\n")
	}

	if len(events) > 0 {
		sb.WriteString("\nTimeline:\n")
		for _, ev := range events {
			t := time.Unix(ev.Timestamp, 0)
			marker := "  "
			switch ev.Level {
			case "error":
				marker = "❌"
			case "warn":
				marker = "⚠️"
			}
			fmt.Fprintf(&sb, "%s %s %s", t.Format("15:04:05"), marker, ev.Phase)
			if ev.Message != "" {
				fmt.Fprintf(&sb, " %s", truncateTelegram(ev.Message, 100))
			}
			sb.WriteString("\n")
		}
	}

	return sb.String()
}
