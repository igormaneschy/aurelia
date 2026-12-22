package telegram

import (
	"context"
	"log"
	"time"

	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

func (bc *BotController) cmdSessionReset(chatID int64, threadID int, userID int64, isPrivateChat bool) (string, error) {
	return bc.resetCurrentSession(chatID, threadID, true, userID, isPrivateChat)
}

func (bc *BotController) resetCurrentSession(chatID int64, threadID int, invalidate bool, userID int64, isPrivateChat bool) (string, error) {
	canceledActive := bc.ResetSession(chatID, threadID, userID, invalidate, isPrivateChat)
	return formatResetSummary(canceledActive), nil
}

// ResetSession cancels an active Telegram pipeline run and clears the PI
// session file. Shared by Telegram /new and TUI /reset.
func (bc *BotController) ResetSession(chatID int64, threadID int, userID int64, invalidateMemory bool, isPrivateChat bool) bool {
	if bc == nil {
		return false
	}
	canceledActive := bc.cancelActiveRun(chatID, threadID, userID)
	bc.cancelPendingHandoffs(chatID, threadID, userID, isPrivateChat)
	bc.clearContinuityNoticeState(chatID, threadID, userID)
	bc.deliveryStore().discard(deliveryScope{ChatID: chatID, ThreadID: threadID, UserID: userID})
	if bc.sessions != nil {
		bc.sessions.ClearSessionForUser(chatID, threadID, userID)
	}
	bc.clearLatestCheckpoint(chatID, threadID)
	log.Printf("session: reset for chat=%d thread=%d user=%d", chatID, threadID, userID)
	return canceledActive
}

// clearLatestCheckpoint removes the pre-reset run checkpoint so a cold-start
// prompt cannot re-inject the conversation the user explicitly discarded.
func (bc *BotController) clearLatestCheckpoint(chatID int64, threadID int) {
	if bc == nil || bc.runLog == nil {
		return
	}
	clearer, ok := bc.runLog.(runlog.CheckpointClearer)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := clearer.ClearLatestCheckpoint(ctx, chatID, threadID); err != nil {
		log.Printf("session: clear latest checkpoint failed chat=%d thread=%d: %v", chatID, threadID, err)
	}
}

// cancelPendingHandoffs expires open ai-memory handoffs for the conversation so
// the next session does not consume a handoff created before the reset.
func (bc *BotController) cancelPendingHandoffs(chatID int64, threadID int, userID int64, isPrivateChat bool) {
	if bc == nil || bc.memoryProvider == nil {
		return
	}
	canceler, ok := bc.memoryProvider.(memorycontext.HandoffCanceler)
	if !ok {
		return
	}
	cwd := bc.currentCwdForContext(chatID, threadID, userID, isPrivateChat)
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := canceler.CancelHandoffs(ctx, scope); err != nil {
		log.Printf("session: cancel pending handoffs failed chat=%d thread=%d: %v", chatID, threadID, err)
	}
}

// ResetSessionForProjectChange clears the PI session after a /cwd change moves
// the conversation to another ai-memory project.
func (bc *BotController) ResetSessionForProjectChange(chatID int64, threadID int, userID int64) {
	if bc == nil {
		return
	}
	bc.cancelActiveRun(chatID, threadID, userID)
	bc.clearContinuityNoticeState(chatID, threadID, userID)
	bc.deliveryStore().discard(deliveryScope{ChatID: chatID, ThreadID: threadID, UserID: userID})
	if bc.sessions != nil {
		bc.sessions.ClearSessionForUser(chatID, threadID, userID)
	}
	bc.clearLatestCheckpoint(chatID, threadID)
	log.Printf("session: project change reset chat=%d thread=%d user=%d", chatID, threadID, userID)
}

func (bc *BotController) cancelActiveRun(chatID int64, threadID int, userID ...int64) bool {
	if bc == nil || bc.pipeline == nil {
		return false
	}
	return bc.pipeline.Cancel(chatID, threadID, userID...)
}

func formatResetSummary(canceledActive bool) string {
	prefix := ""
	if canceledActive {
		prefix = "🛑 Processamento em andamento interrompido.\n"
	}
	return prefix + "🗑️ Sessão resetada. Próxima mensagem inicia conversa nova."
}
