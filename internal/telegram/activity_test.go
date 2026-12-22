package telegram

import (
	"sync"
	"testing"
	"time"

	"gopkg.in/telebot.v3"
)

type gatedActionSender struct {
	mu      sync.Mutex
	calls   int
	actions []telebot.ChatAction
	started chan struct{}
	release chan struct{}
}

func newGatedActionSender() *gatedActionSender {
	return &gatedActionSender{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (f *gatedActionSender) Notify(to telebot.Recipient, action telebot.ChatAction, until ...int) error {
	f.mu.Lock()
	f.calls++
	f.actions = append(f.actions, action)
	f.mu.Unlock()
	f.started <- struct{}{}
	<-f.release
	return nil
}

func (f *gatedActionSender) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeRecipient struct {
	id int64
}

func (f fakeRecipient) Recipient() string {
	return ""
}

func awaitActionNotification(t *testing.T, sender *gatedActionSender) {
	t.Helper()
	select {
	case <-sender.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for chat action notification")
	}
}

func releaseActionNotification(sender *gatedActionSender) {
	sender.release <- struct{}{}
}

func assertNoActionNotification(t *testing.T, sender *gatedActionSender, wait time.Duration) {
	t.Helper()
	select {
	case <-sender.started:
		sender.release <- struct{}{}
		t.Fatal("chat action notification started after stop")
	case <-time.After(wait):
	}
}

func TestChatActionLoop_SendsRepeatedNotificationsUntilStopped(t *testing.T) {
	t.Parallel()

	sender := newGatedActionSender()
	stop := startChatActionLoop(sender, fakeRecipient{id: 1}, telebot.Typing, time.Millisecond, 0)
	defer stop()

	awaitActionNotification(t, sender)
	releaseActionNotification(sender)
	awaitActionNotification(t, sender)
	releaseActionNotification(sender)
	awaitActionNotification(t, sender)

	stop()
	releaseActionNotification(sender)
	assertNoActionNotification(t, sender, 50*time.Millisecond)

	if got := sender.callCount(); got != 3 {
		t.Fatalf("notifications = %d, want 3 (repeated until stopped, none after)", got)
	}
}

func TestChatActionLoop_StopReturnsImmediatelyWhileNotificationInFlight(t *testing.T) {
	t.Parallel()

	sender := newGatedActionSender()
	stop := startChatActionLoop(sender, fakeRecipient{id: 1}, telebot.Typing, time.Millisecond, 0)
	awaitActionNotification(t, sender)

	stopDone := make(chan struct{})
	go func() {
		stop()
		stop()
		close(stopDone)
	}()
	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("stop blocked while a notification was in flight")
	}

	releaseActionNotification(sender)
	assertNoActionNotification(t, sender, 50*time.Millisecond)

	if got := sender.callCount(); got != 1 {
		t.Fatalf("notifications after stop = %d, want 1", got)
	}
}
