package telegram

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/igormaneschy/aurelia/internal/memorycontext"
)

func (bc *BotController) cmdMemoryStatus(chatID int64, threadID int, userID int64, isPrivateChat bool) (string, error) {
	if bc.memoryProvider == nil {
		return "🧠 **Memory — ai-memory**\n\nMemory provider is not configured.", nil
	}
	cwd := bc.currentCwdForContext(chatID, threadID, userID, isPrivateChat)
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return "🧠 **Memory — ai-memory**\n\nNo ai-memory project is bound for this conversation. Use `/cwd` to bind a project.", nil
	}
	status, err := bc.memoryProvider.Status(context.Background(), scope)
	sessionFile := ""
	if bc.sessions != nil {
		sessionFile = bc.sessions.GetSession(chatID, threadID, userID)
	}
	if err != nil {
		log.Printf("command: memory status ai-memory error chat=%d thread=%d: %v", chatID, threadID, err)
		continuity := memorycontext.Continuity{State: memorycontext.ContinuityUnavailable, Project: scope.ProjectRef()}
		return fmt.Sprintf("🧠 **Memory — ai-memory**\n\nProject: `%s`\nPages: 0\nObservations: 0\nSessions: 0\nPending handoffs: 0\nDegraded: true\n%s",
			scope.ProjectRef(), formatContinuityLine(continuity)), nil
	}
	continuity := memorycontext.ResolveContinuity(scope, sessionFile, status)
	return fmt.Sprintf("🧠 **Memory — ai-memory**\n\nProject: `%s`\nPages: %d\nObservations: %d\nSessions: %d\nPending handoffs: %d\nDegraded: %t\n%s",
		scope.ProjectRef(), status.Pages, status.Observations, status.Sessions, status.PendingHandoffs, status.Degraded, formatContinuityLine(continuity)), nil
}

// continuityStatusLine resolves the presentation-only resume state for the
// conversation. A memory outage degrades to an unavailable line and never
// blocks the command or declares a resume.
func (bc *BotController) continuityStatusLine(chatID int64, threadID int, userID int64, cwd string) string {
	if bc == nil || bc.memoryProvider == nil {
		return ""
	}
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return formatContinuityLine(memorycontext.Continuity{State: memorycontext.ContinuityNone})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	status, err := bc.memoryProvider.Status(ctx, scope)
	if err != nil {
		log.Printf("command: continuity ai-memory status error chat=%d thread=%d: %v", chatID, threadID, err)
		return formatContinuityLine(memorycontext.Continuity{
			State:   memorycontext.ContinuityUnavailable,
			Project: scope.ProjectRef(),
		})
	}
	sessionFile := ""
	if bc.sessions != nil {
		sessionFile = bc.sessions.GetSession(chatID, threadID, userID)
	}
	return formatContinuityLine(memorycontext.ResolveContinuity(scope, sessionFile, status))
}

// formatContinuityLine renders metadata only, never handoff content.
func formatContinuityLine(c memorycontext.Continuity) string {
	switch c.State {
	case memorycontext.ContinuityConfirmed:
		line := fmt.Sprintf("📥 Retomada confirmada · projeto `%s`", c.Project)
		if c.Origin != "" {
			line += fmt.Sprintf(" · origem `%s`", c.Origin)
		}
		return line
	case memorycontext.ContinuityUnavailable:
		if c.Project == "" {
			return "⚠️ Contexto de memória indisponível — sem retomada"
		}
		return fmt.Sprintf("⚠️ Contexto de memória indisponível · projeto `%s` — sem retomada", c.Project)
	case memorycontext.ContinuityUnknown:
		line := "❔ Retomada sem confirmação"
		if c.Project != "" {
			line += fmt.Sprintf(" · projeto `%s`", c.Project)
		}
		if c.PendingHandoffs > 0 {
			line += fmt.Sprintf(" · handoffs pendentes: %d", c.PendingHandoffs)
		}
		return line
	default:
		if c.Project == "" {
			return "📭 Sem projeto vinculado — nenhum contexto externo carregado"
		}
		return fmt.Sprintf("📭 Sem contexto de retomada · projeto `%s`", c.Project)
	}
}

func (bc *BotController) cmdMemoryCheckpoint(chatID int64, threadID int, userID int64, isPrivateChat bool, text string) (string, error) {
	return "🧠 ai-memory mode: local checkpoints are replaced by ai-memory handoff/session pages. Ask the assistant to save a durable page or use the memory tools.", nil
}
