package telegram

import "testing"

// A job created through the Telegram creation path has no outbox row, so the
// creation reply is its only card and the dispatcher posts nothing for it.
func TestCronCardOrigin_TelegramCreatedJobGetsNoCard(t *testing.T) {
	t.Parallel()

	bc, store, _ := newStoreFlowController(t)
	bc.allowedUsers = map[int64]struct{}{100: {}}
	c := storeFlowContext("")
	createPendingJob(t, bc, c)

	rec := &recordingSend{}
	pollCardsThrough(t, bc, store, rec)
	if len(rec.chats) != 0 {
		t.Fatalf("a Telegram-created pending job must get no activation card, got sends to %v", rec.chats)
	}
}
