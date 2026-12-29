package telegram

import (
	"context"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// NewCronApprovalNoticeDispatcher wires approval-invalidation notices to this bot. It returns nil
// when the bot has no API client or no store is given.
func (bc *BotController) NewCronApprovalNoticeDispatcher(store cron.ApprovalNoticeStore) *cron.ApprovalNoticeDispatcher {
	if store == nil || bc.bot == nil {
		return nil
	}
	return cron.NewApprovalNoticeDispatcher(store, cronNoticeSender{send: bc.bot, token: bc.bot.Token},
		cronCardPolicy{bc: bc}, cronCardClock{})
}

// cronNoticeSender posts the notice as plain text, with no markup. Token is redacted from errors.
type cronNoticeSender struct {
	send  messageSender
	token string
}

// SendApprovalNotice posts one notice to its destination chat and thread.
func (s cronNoticeSender) SendApprovalNotice(ctx context.Context, n cron.ApprovalNotice) error {
	opts := &telebot.SendOptions{ThreadID: n.ThreadID}
	err := sendWithContext(ctx, func() error {
		_, err := s.send.Send(&telebot.Chat{ID: n.ChatID}, n.Text, opts)
		return err
	})
	return sanitizeTelegramError(s.token, err)
}
