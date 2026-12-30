package telegram

import (
	"context"
	"fmt"
	"github.com/igormaneschy/aurelia/internal/pipeline"
	"log"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

func (bc *BotController) cmdStatus(chatID int64, threadID int, userID int64, isPrivateChat bool) (string, error) {
	lines := []string{"**Status da Aurelia**\n"}
	lines = append(lines, bc.statusBridgeLine())
	lines = append(lines, statusWorkLines(bc.currentWorkStatus(chatID, threadID, userID))...)
	lines = append(lines, bc.statusProfilesLine())
	lines = append(lines, bc.statusCronLine(chatID)...)
	if bc.config != nil {
		lines = append(lines, fmt.Sprintf("⚙️ Modelo: **%s**", bc.config.ModelDisplayName()))
	}
	lines = append(lines, bc.statusSessionLines(chatID, threadID, userID, isPrivateChat)...)
	lines = append(lines, bc.statusToolLines(chatID, threadID, userID)...)
	if line := bc.deliveryStatusLine(chatID, threadID, userID); line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// statusBridgeLine pings the bridge and renders the processor status line.
func (bc *BotController) statusBridgeLine() string {
	bridgeStatus := "desligado"
	if bc.bridge != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := bc.bridge.Ping(ctx); err == nil {
			bridgeStatus = "online"
		} else {
			bridgeStatus = "offline"
		}
	}
	return fmt.Sprintf("🧠 Processador: **%s**", bridgeStatus)
}

// statusProfilesLine renders the available-profiles count line.
func (bc *BotController) statusProfilesLine() string {
	agentCount := 0
	if bc.agents != nil {
		agentCount = len(bc.agents.Agents())
	}
	return fmt.Sprintf("🤖 Perfis disponíveis: **%d**", agentCount)
}

// statusCronLine renders the active-jobs count line. It returns no line when
// cron is unavailable or listing fails, matching the original skip behavior.
func (bc *BotController) statusCronLine(chatID int64) []string {
	if bc.cronHandler == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	jobs, err := bc.cronHandler.service.ListJobs(ctx, chatID)
	if err != nil {
		return nil
	}
	active := 0
	for _, j := range jobs {
		if j.Active {
			active++
		}
	}
	return []string{fmt.Sprintf("⏰ Agendamentos ativos: **%d**", active)}
}

// statusSessionLines renders the directory, session and continuity lines for
// the conversation, using the post-AUR-107 private/group CWD resolver.
func (bc *BotController) statusSessionLines(chatID int64, threadID int, userID int64, isPrivateChat bool) []string {
	if bc.sessions == nil {
		return nil
	}
	cwd := bc.currentCwdForContext(chatID, threadID, userID, isPrivateChat)
	var lines []string
	if cwd != "" {
		lines = append(lines, fmt.Sprintf("📂 Diretório: `%s`", cwd))
	}
	if _, active := bc.sessions.GetSessionWithState(chatID, threadID, userID); active {
		lines = append(lines, "💬 Sessão: conversa ativa")
	} else {
		lines = append(lines, "💬 Sessão: nenhuma conversa ativa no momento")
	}
	if line := bc.continuityStatusLine(chatID, threadID, userID, cwd); line != "" {
		lines = append(lines, line)
	}
	return lines
}

// statusToolLines renders the active-tool snapshot lines when tools are active.
func (bc *BotController) statusToolLines(chatID int64, threadID int, userID int64) []string {
	if bc.pipeline == nil {
		return nil
	}
	snap := bc.pipeline.GetActiveToolSnapshot(chatID, threadID, userID)
	if snap.ToolCount == 0 {
		return nil
	}
	lines := []string{"🔧 Trabalho atual: usando ferramentas"}
	if snap.LoopWarned {
		lines = append(lines, "⚠️ Notei repetição no trabalho atual e já pedi uma consolidação.")
	}
	return lines
}

// cmdUsage renders the live session usage (context and cost) from the Bridge
// session stats. A missing session or a stats failure degrades to an explicit
// message — never silence, never a raw error.
func (bc *BotController) cmdUsage(chatID int64, threadID int, userID int64) (string, error) {
	if bc.bridge == nil {
		return "📊 Uso da sessão indisponível: processador não configurado.", nil
	}
	sessionFile := ""
	if bc.sessions != nil {
		sessionFile = bc.sessions.GetSession(chatID, threadID, userID)
	}
	if sessionFile == "" {
		return "📊 Nenhuma sessão ativa ainda. Envie uma mensagem para começar.", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	stats, err := bc.bridge.GetSessionStats(ctx, bridge.RequestOptions{
		ChatID:   chatID,
		ThreadID: threadID,
		UserID:   userID,
		Resume:   sessionFile,
	})
	if err != nil || stats == nil {
		log.Printf("usage: get-session-stats failed chat=%d thread=%d session=%s kind=%s cause=%q", chatID, threadID, filepath.Base(sessionFile), bridge.SessionStatsKindOf(err), pipeline.RedactSessionErrorText(err, sessionFile))
		return bridge.SessionStatsMessage(err), nil
	}

	if bc.richMessagesEnabled() {
		return formatSessionUsageTable(stats), nil
	}
	return formatSessionUsage(stats), nil
}

// formatSessionUsage renders the session usage: current context relative to
// the model window first, then cumulative billing totals. Pure and bounded so
// it can be unit-tested without a bridge.
func formatSessionUsage(stats *bridge.SessionStats) string {
	if stats == nil {
		return "📊 Não consegui ler o uso da sessão agora. Tente novamente em instantes."
	}
	lines := []string{"**Uso da sessão**\n"}
	switch {
	case stats.ContextWindow > 0:
		lines = append(lines, fmt.Sprintf("🧠 Contexto: **%s / %s tokens** (%.0f%% da janela)",
			formatTokenCount(int64(stats.ContextTokens)), formatTokenCount(int64(stats.ContextWindow)), stats.ContextUsagePct))
	case stats.ContextUsagePct > 0:
		lines = append(lines, fmt.Sprintf("🧠 Contexto: **%.0f%%** da janela do modelo", stats.ContextUsagePct))
	default:
		lines = append(lines, "🧠 Contexto: indisponível nesta janela")
	}
	// Cumulative billing totals (not the context size).
	lines = append(lines, fmt.Sprintf("💵 Custo acumulado: **$%.4f** · Respostas: **%d** · Mensagens: **%d**",
		stats.Cost, stats.AssistantMessages, stats.TotalMessages))
	lines = append(lines, fmt.Sprintf("📊 Billing: in **%s** · out **%s** tokens",
		formatTokenCount(int64(stats.InputTokens)), formatTokenCount(int64(stats.OutputTokens))))
	return strings.Join(lines, "\n")
}

// formatTokenCount renders a token count compactly (121000 -> "121k").
func formatTokenCount(n int64) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// statusRunLogSummary returns formatted lines describing the latest run state,
// including run_id, status, provider/model, duration, cost, and a checkpoint
// excerpt. The output is concise and redacted. The latest run is user-scoped:
// in a shared chat/thread only the requesting user's own runs are shown.
func statusRunLogSummary(rl runlog.Store, chatID int64, threadID int, userID int64) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	record, err := rl.LatestForUser(ctx, chatID, threadID, userID)
	if err != nil || record == nil {
		return nil
	}

	var lines []string
	lines = append(lines, statusRunLine(record, runStatusEmoji(record.Status), runLogElapsed(record)))
	if record.Provider != "" || record.Model != "" {
		lines = append(lines, statusRunModelLine(record))
	}
	if record.CostUSD > 0 || record.InputTokens > 0 {
		lines = append(lines, fmt.Sprintf("💰 tokens: %d in / %d out · $%.4f",
			record.InputTokens, record.OutputTokens, record.CostUSD))
	}
	if record.Status == runlog.RunFailed || record.Status == runlog.RunTimedOut {
		if errMsg := statusRunErrorText(record); errMsg != "" {
			// Redact secrets but show the error class.
			lines = append(lines, fmt.Sprintf("❌ Erro: `%s`", redactedExcerpt(errMsg)))
		}
	}
	if record.AgentName != "" {
		lines = append(lines, fmt.Sprintf("🤖 Agent: **%s**", record.AgentName))
	}
	if record.Checkpoint != "" {
		lines = append(lines, fmt.Sprintf("📋 Checkpoint: `%s`", redactedExcerpt(record.Checkpoint)))
	}
	if record.Status != runlog.RunCompleted {
		lines = append(lines, "💡 Digite **\"continua\"** para retomar de onde parou.")
	}
	return lines
}

// runStatusEmoji maps a run status to its display emoji.
func runStatusEmoji(status runlog.RunStatus) string {
	switch status {
	case runlog.RunRunning:
		return "🟡"
	case runlog.RunCompleted:
		return "✅"
	case runlog.RunTimedOut:
		return "⏰"
	case runlog.RunCanceled:
		return "🛑"
	case runlog.RunFailed:
		return "❌"
	}
	return "⬜"
}

// runLogElapsed renders the human-readable elapsed time of a run.
func runLogElapsed(record *runlog.RunRecord) string {
	when := "agora"
	if !record.StartedAt.IsZero() {
		if ago := time.Since(record.StartedAt).Round(time.Second); ago > 0 {
			when = ago.String() + " atrás"
		}
	}
	return when
}

// statusRunLine renders the status line: emoji, status, short run id, elapsed
// time and, when available, the rounded duration.
func statusRunLine(record *runlog.RunRecord, emoji, when string) string {
	rid := record.RunID
	if len(rid) > 8 {
		rid = rid[:8]
	}
	line := fmt.Sprintf("%s Última execução: **%s** · `%s` (%s)", emoji, record.Status, rid, when)
	if record.DurationMs > 0 {
		dur := time.Duration(record.DurationMs) * time.Millisecond
		line += fmt.Sprintf(" · %s", dur.Round(time.Second))
	}
	return line
}

// statusRunModelLine renders the provider/model line with a fallback marker.
func statusRunModelLine(record *runlog.RunRecord) string {
	line := fmt.Sprintf("⚙️ Modelo: **%s/%s**", record.Provider, record.Model)
	if record.UsedFallback {
		line += " ⚠️ fallback"
	}
	return line
}

// statusRunErrorText returns the error text for terminal failures, preferring
// the timeout origin when set.
func statusRunErrorText(record *runlog.RunRecord) string {
	if record.TimeoutOrigin != "" {
		return fmt.Sprintf("timeout: %s", record.TimeoutOrigin)
	}
	return record.Error
}

// redactedExcerpt redacts secrets first, then truncates rune-safe to 200
// runes. Redaction-before-truncation order is load-bearing: a secret sliced
// in half evades detection.
func redactedExcerpt(s string) string {
	s = statusRedactSecrets(s)
	runes := []rune(s)
	if len(runes) > 200 {
		return string(runes[:200]) + "..."
	}
	return s
}

func (bc *BotController) currentWorkStatus(chatID int64, threadID int, userID int64) (string, int) {
	if bc == nil || bc.pipeline == nil {
		return "", 0
	}
	return bc.pipeline.WorkStatus(chatID, threadID, userID)
}

func statusWorkLines(description string, queueSize int) []string {
	if strings.TrimSpace(description) == "" {
		return nil
	}
	lines := []string{fmt.Sprintf("⏳ Em andamento: %s", description)}
	if queueSize > 0 {
		lines = append(lines, "📨 Mensagens recentes já foram entregues ao PI SDK.")
	}
	return lines
}

// Pre-compiled redaction regexes for status checkpoint output.
var (
	statusAPIKeyRE     = regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}`)
	statusGHTokenRE    = regexp.MustCompile(`\bghp_[A-Za-z0-9]{36}`)
	statusAWSKeyRE     = regexp.MustCompile(`\bAKIA[A-Z0-9]{16}`)
	statusJWTRE        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+`)
	statusBearerRE     = regexp.MustCompile(`(?i)(Authorization:\s*(?:Bearer|Basic)\s+)\S+`)
	statusPasswordRE   = regexp.MustCompile(`(?i)(password|secret|client_secret|api_key|access_token|refresh_token)\s*[=:]\s*\S+`)
	statusPrivateKeyRE = regexp.MustCompile(`(?s)-----BEGIN (?:OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----.*?-----END (?:OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----`)
)

// statusRedactSecrets applies credential redaction for status display.
// Patterns mirror the pipeline redactor but are simpler (only for checkpoint
// excerpts in /status output, not full prompt content).
func statusRedactSecrets(s string) string {
	result := s
	result = statusAPIKeyRE.ReplaceAllString(result, "[API_KEY_REDACTED]")
	result = statusGHTokenRE.ReplaceAllString(result, "[GH_TOKEN_REDACTED]")
	result = statusAWSKeyRE.ReplaceAllString(result, "[AWS_KEY_REDACTED]")
	result = statusJWTRE.ReplaceAllString(result, "[JWT_REDACTED]")
	result = statusBearerRE.ReplaceAllString(result, "$1[REDACTED]")
	result = statusPasswordRE.ReplaceAllString(result, "[CREDENTIAL_REDACTED]")
	result = statusPrivateKeyRE.ReplaceAllString(result, "[PRIVATE_KEY_BLOCK_REDACTED]")
	return result
}
