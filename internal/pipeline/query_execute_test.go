package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// AUR-033 regression: the proxy must stop when the query context ends even if
// the bridge source never closes.
func TestProxyChannelStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	src := make(chan bridge.Event)
	out := proxyChannel(ctx, nil, src)
	cancel()

	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("expected the proxy output to close after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("proxy did not stop after cancellation")
	}
}

// AUR-033 regression: a consumer that stops reading must not leave the proxy
// blocked on the output channel forever.
func TestProxyChannelStopsWhenConsumerStopsReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	src := make(chan bridge.Event, 32)
	for i := 0; i < cap(src); i++ {
		src <- bridge.Event{Type: "data"}
	}
	out := proxyChannel(ctx, nil, src)
	cancel()

	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-out:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("proxy did not close after cancellation with a full output buffer")
		}
	}
}

// AUR-033 regression: the terminal-error drain must stop on cancellation even
// when the source never closes.
func TestDrainChannelStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	src := make(chan bridge.Event)
	done := make(chan struct{})
	go func() {
		drainChannel(ctx, src)
		close(done)
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("drain did not stop after cancellation")
	}
}
