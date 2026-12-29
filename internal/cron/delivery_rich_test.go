package cron

import (
	"context"
	"testing"
)

// richMockSender records calls on the optional rich result path.
type richMockSender struct {
	mockSender
	richCalls  int
	richText   string
	richThread int
}

func (m *richMockSender) SendRichResult(chatID int64, threadID int, text string) error {
	m.richCalls++
	m.richText = text
	m.richThread = threadID
	return nil
}

func TestDeliverSuccessUsesRichResultSender(t *testing.T) {
	sender := &richMockSender{}
	d := NewTelegramDelivery(sender)
	job := CronJob{ID: "12345678-abcd", TargetChatID: 42}
	if err := d.Deliver(context.Background(), job, &ExecutionResult{Output: "hello world"}, nil); err != nil {
		t.Fatal(err)
	}
	if sender.richCalls != 1 || sender.lastText != "" {
		t.Fatalf("success must use the rich result path only: rich=%d classic=%q", sender.richCalls, sender.lastText)
	}
	if want := "📋 Resultado agendamento (12345678):\n\nhello world"; sender.richText != want {
		t.Fatalf("result text changed: %q", sender.richText)
	}
}

func TestDeliverFailureNeverUsesRichResultSender(t *testing.T) {
	sender := &richMockSender{}
	d := NewTelegramDelivery(sender)
	job := CronJob{ID: "12345678-abcd", TargetChatID: 42}
	if err := d.Deliver(context.Background(), job, nil, context.Canceled); err != nil {
		t.Fatal(err)
	}
	if sender.richCalls != 0 || sender.lastText == "" {
		t.Fatalf("failure must stay classic: rich=%d", sender.richCalls)
	}
}
