package pipeline

import (
	"context"
	"testing"
)

func TestPipelineTurnCompletePreservesOpaqueTurnCorrelation(t *testing.T) {
	const correlation = "opaque:turn/42?payload=<never-parsed>&space=yes"
	type completedTurn struct {
		chatID        int64
		threadID      int
		userID        int64
		isPrivateChat bool
		correlation   string
	}
	var got completedTurn
	s := NewService(Config{OnTurnComplete: func(chatID int64, threadID int, userID int64, isPrivateChat bool, turnCorrelation string) {
		got = completedTurn{chatID: chatID, threadID: threadID, userID: userID, isPrivateChat: isPrivateChat, correlation: turnCorrelation}
	}})
	s.afterSuccessfulTurn(42, 7, "prompt", "reply", "run-1", 123, true, runOwnership{ctx: contextWithTurnCorrelation(context.Background(), correlation)})
	want := completedTurn{chatID: 42, threadID: 7, userID: 123, isPrivateChat: true, correlation: correlation}
	if got != want {
		t.Fatalf("OnTurnComplete args = %+v, want %+v", got, want)
	}
}

func TestPipelineTurnCompleteRecoversFromCallbackPanic(t *testing.T) {
	s := NewService(Config{OnTurnComplete: func(int64, int, int64, bool, string) {
		panic("callback panic")
	}})
	s.afterSuccessfulTurn(42, 0, "prompt", "reply", "run-2", 123, false, runOwnership{ctx: contextWithTurnCorrelation(context.Background(), "opaque-panic")})
}
