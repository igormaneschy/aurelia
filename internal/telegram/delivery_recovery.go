package telegram

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

func isRecoveryConfirmationText(raw string) bool {
	lower := stripAccents(strings.ToLower(strings.TrimSpace(raw)))
	lower = stripBotMention(lower)
	return strings.Contains(lower, "confirm") || strings.Contains(lower, "mesmo assim")
}

func (bc *BotController) cmdRecoverDelivery(chatID int64, threadID int, userID int64, rawText string) (string, error) {
	scope := deliveryScope{ChatID: chatID, ThreadID: threadID, UserID: userID}
	store := bc.deliveryStore()
	item, expired := store.get(scope)
	if item == nil {
		if expired {
			return "⚠️ Entrega anterior indisponível: o conteúdo pendente expirou (15 min).", nil
		}
		return bc.unavailableRecoveryMessage(scope), nil
	}
	if item.Uncertain && !isRecoveryConfirmationText(rawText) {
		return fmt.Sprintf(
			"⚠️ A entrega anterior é incerta: o Telegram pode já ter recebido até %d de %d partes. "+
				"Para reenviar as partes pendentes mesmo assim (risco de duplicidade), envie `/recuperar confirmar`.",
			item.NextPart-1, item.TotalParts,
		), nil
	}
	return bc.resendPendingDelivery(scope, item), nil
}

func (bc *BotController) unavailableRecoveryMessage(scope deliveryScope) string {
	if bc.runLog == nil {
		return "Nenhuma entrega pendente nesta conversa."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	record, err := bc.runLog.LatestForUser(ctx, scope.ChatID, scope.ThreadID, scope.UserID)
	if err == nil && record != nil {
		switch record.DeliveryState {
		case runlog.DeliveryStatePartial, runlog.DeliveryStateFailed, runlog.DeliveryStateUncertain:
			return "⚠️ Entrega anterior indisponível para reenvio: o conteúdo expirou ou o serviço reiniciou."
		case runlog.DeliveryStateDelivered:
			return "✅ A última entrega já foi concluída; não há partes pendentes."
		}
	}
	anyRecord, err := bc.runLog.Latest(ctx, scope.ChatID, scope.ThreadID)
	if err == nil && anyRecord != nil && anyRecord.UserID != scope.UserID {
		switch anyRecord.DeliveryState {
		case runlog.DeliveryStatePartial, runlog.DeliveryStateFailed, runlog.DeliveryStateUncertain:
			return "⚠️ Entrega indisponível para este escopo: o conteúdo pendente pertence a outro usuário ou tópico."
		}
	}
	return "Nenhuma entrega pendente nesta conversa."
}

func (bc *BotController) resendPendingDelivery(scope deliveryScope, item *pendingDelivery) string {
	sender := bc.deliverySender
	if sender == nil && bc.bot != nil {
		sender = bc.bot
	}
	if sender == nil {
		return "⚠️ Reenvio indisponível: transporte não configurado."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	result, remaining, err := sendPartsWithContext(
		ctx,
		sender,
		&telebot.Chat{ID: scope.ChatID},
		item.Parts,
		item.NextPart,
		item.TotalParts,
		scope.ThreadID,
		nil,
	)
	store := bc.deliveryStore()
	if len(remaining) > 0 && !result.Complete() {
		store.put(scope, &pendingDelivery{
			RunID:      item.RunID,
			Parts:      remaining,
			NextPart:   result.ConfirmedParts + 1,
			TotalParts: result.TotalParts,
			Uncertain:  result.Uncertain,
			Reason:     result.Reason,
		})
	} else {
		store.discard(scope)
	}
	bc.updateDeliveryRunLog(item.RunID, result)
	if err != nil || !result.Complete() {
		return fmt.Sprintf("⚠️ Reenvio interrompido: %s (%d/%d partes confirmadas). %s",
			result.State, result.ConfirmedParts, result.TotalParts, recoveryNextStep(result))
	}
	resent := result.ConfirmedParts - (item.NextPart - 1)
	return fmt.Sprintf("✅ Entrega reenviada: %d parte(s) pendente(s) confirmada(s) no mesmo tópico.", resent)
}

func recoveryNextStep(result pipelinepkg.DeliveryResult) string {
	if result.Uncertain {
		return "Use `/recuperar confirmar` para tentar novamente (risco de duplicidade)."
	}
	if result.Reason != "" {
		return "Use `/recuperar` para tentar novamente."
	}
	return ""
}

func (bc *BotController) updateDeliveryRunLog(runID string, result pipelinepkg.DeliveryResult) {
	if bc.runLog == nil || runID == "" {
		return
	}
	state := result.State
	reason := result.Reason
	if result.Complete() {
		state = runlog.DeliveryStateDelivered
		reason = "recovered"
	}
	if state == "" {
		state = runlog.DeliveryStateFailed
	}
	if reason == "" {
		reason = "recovery_incomplete"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	confirmed := result.ConfirmedParts
	if err := bc.runLog.Update(ctx, runlog.RunUpdate{
		RunID:             runID,
		DeliveryState:     &state,
		DeliveryConfirmed: &confirmed,
		DeliveryReason:    &reason,
	}); err != nil {
		log.Printf("delivery: failed to update recovery runlog %s: %v", runID, err)
	}
}

func (bc *BotController) deliveryStatusLine(chatID int64, threadID int, userID int64) string {
	if bc == nil {
		return ""
	}
	scope := deliveryScope{ChatID: chatID, ThreadID: threadID, UserID: userID}
	if item, expired := bc.deliveryStore().get(scope); item != nil {
		if item.Uncertain {
			return fmt.Sprintf("📬 Entrega incerta (%d/%d partes confirmadas): envie `/recuperar confirmar` para decidir o reenvio.", item.NextPart-1, item.TotalParts)
		}
		return fmt.Sprintf("📬 Entrega pendente (%d/%d partes confirmadas): envie `/recuperar` para reenviar.", item.NextPart-1, item.TotalParts)
	} else if expired {
		return "📬 Entrega anterior expirou e está indisponível para reenvio."
	}
	if bc.runLog == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	record, err := bc.runLog.LatestForUser(ctx, chatID, threadID, userID)
	if err != nil || record == nil {
		return ""
	}
	switch record.DeliveryState {
	case runlog.DeliveryStatePartial:
		return fmt.Sprintf("📬 Última entrega parcial (%d parte(s) confirmada(s)): conteúdo indisponível para reenvio (expirado ou após reinício).", record.DeliveryConfirmed)
	case runlog.DeliveryStateFailed:
		return "📬 Última entrega falhou: conteúdo indisponível para reenvio (expirado ou após reinício)."
	case runlog.DeliveryStateUncertain:
		return fmt.Sprintf("📬 Última entrega incerta (%d parte(s) confirmada(s)): conteúdo indisponível para reenvio (expirado ou após reinício).", record.DeliveryConfirmed)
	}
	return ""
}
