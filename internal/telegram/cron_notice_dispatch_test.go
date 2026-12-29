package telegram

import (
	"context"
	"errors"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// The notice goes to the given chat and thread as plain text, with no parse mode.
func TestCronNoticeSenderPostsPlainTextToChatAndThread(t *testing.T) {
	send := &recordingSend{}
	sender := cronNoticeSender{send: send, token: "test-token"}
	err := sender.SendApprovalNotice(context.Background(), cron.ApprovalNotice{JobID: "job-1", ChatID: -100, ThreadID: 7, Text: "texto"})
	if err != nil {
		t.Fatalf("SendApprovalNotice() error = %v", err)
	}
	if len(send.chats) != 1 || send.chats[0] != -100 {
		t.Fatalf("chats = %v, want [-100]", send.chats)
	}
	if len(send.texts) != 1 || send.texts[0] != "texto" {
		t.Fatalf("texts = %v, want [texto]", send.texts)
	}
	opts := send.opts[0]
	if opts == nil || opts.ThreadID != 7 || opts.ParseMode != "" {
		t.Fatalf("send options = %+v, want thread 7 and no parse mode", opts)
	}
}

// A transport failure is returned, so the dispatcher can retry.
func TestCronNoticeSenderReturnsTransportError(t *testing.T) {
	send := &recordingSend{errs: []error{errors.New("telegram unavailable")}}
	sender := cronNoticeSender{send: send, token: "test-token"}
	if err := sender.SendApprovalNotice(context.Background(), cron.ApprovalNotice{ChatID: 1, Text: "x"}); err == nil {
		t.Fatal("transport error was swallowed")
	}
}
