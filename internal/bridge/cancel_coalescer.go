package bridge

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

const cancelFlightTimeout = detachedQueryCancelTimeout

type cancelFlightKey struct {
	generation uint64
	target     string
}

type cancelFlight struct {
	done     chan struct{}
	err      error
	cancel   context.CancelFunc
	finished bool
	waiters  int
}

// cancelCoalescer single-flights cancellation commands per child generation and
// target request ID. Completed outcomes are removed and never cached.
type cancelCoalescer struct {
	mu      sync.Mutex
	flights map[cancelFlightKey]*cancelFlight
}

func newCancelCoalescer() *cancelCoalescer {
	return &cancelCoalescer{flights: make(map[cancelFlightKey]*cancelFlight)}
}

func (c *cancelCoalescer) do(ctx context.Context, key cancelFlightKey, op func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	flight := c.join(key, op)
	select {
	case <-flight.done:
		return flight.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *cancelCoalescer) join(key cancelFlightKey, op func(context.Context) error) *cancelFlight {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flights == nil {
		c.flights = make(map[cancelFlightKey]*cancelFlight)
	}
	flight := c.flights[key]
	if flight == nil || flight.finished {
		opCtx, cancel := context.WithTimeout(context.Background(), cancelFlightTimeout)
		flight = &cancelFlight{done: make(chan struct{}), cancel: cancel}
		c.flights[key] = flight
		go c.runFlight(key, flight, opCtx, op)
	}
	flight.waiters++
	return flight
}

func (c *cancelCoalescer) runFlight(key cancelFlightKey, flight *cancelFlight, ctx context.Context, op func(context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("bridge: panic in cancel flight", "target", key.target, "error", r)
			c.finishFlight(key, flight, fmt.Errorf("bridge: cancel flight panic: %v", r))
		}
	}()
	c.finishFlight(key, flight, op(ctx))
}

func (c *cancelCoalescer) finishFlight(key cancelFlightKey, flight *cancelFlight, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if flight.finished {
		return
	}
	c.completeLocked(key, flight, err)
}

func (c *cancelCoalescer) completeLocked(key cancelFlightKey, flight *cancelFlight, err error) {
	flight.finished = true
	flight.err = err
	if c.flights[key] == flight {
		delete(c.flights, key)
	}
	if flight.cancel != nil {
		flight.cancel()
	}
	close(flight.done)
}

func (c *cancelCoalescer) invalidateAll(err error) {
	c.invalidate(func(cancelFlightKey) bool { return true }, err)
}

func (c *cancelCoalescer) invalidateGeneration(generation uint64, err error) {
	c.invalidate(func(key cancelFlightKey) bool { return key.generation == generation }, err)
}

func (c *cancelCoalescer) invalidate(match func(cancelFlightKey) bool, err error) {
	if err == nil {
		err = context.Canceled
	}
	var wake []*cancelFlight
	c.mu.Lock()
	for key, flight := range c.flights {
		if !match(key) || flight.finished {
			continue
		}
		flight.finished = true
		flight.err = err
		delete(c.flights, key)
		if flight.cancel != nil {
			flight.cancel()
		}
		wake = append(wake, flight)
	}
	c.mu.Unlock()
	for _, flight := range wake {
		close(flight.done)
	}
}
