package telegram

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/session"
)

func TestTelegramNotifiableColdSessionsSkipsLocalIDs(t *testing.T) {
	infos := []session.Info{
		{ChatID: 123, ThreadID: 0},
		{ChatID: -9000001, ThreadID: 0},
		{ChatID: 0, ThreadID: 0},
		{ChatID: -42, ThreadID: 0},
		{ChatID: 456, ThreadID: 7},
	}
	got := telegramNotifiableColdSessions(infos)
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want 2: %+v", len(got), got)
	}
	if got[0].ChatID != 123 || got[1].ChatID != 456 {
		t.Fatalf("unexpected sessions: %+v", got)
	}
}
